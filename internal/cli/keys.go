package cli

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// keyCommand manages project master keys without compiling or starting an application.
func keyCommand(ctx context.Context, project string, args []string, out, diagnostics io.Writer) error {
	if len(args) == 0 {
		return errors.New("usage: hypercube key <generate|rotate> [--show|--prepare|--activate ID]")
	}
	action := args[0]
	if action != "generate" && action != "rotate" {
		return errors.New("unknown key action")
	}
	f := flag.NewFlagSet("key "+action, flag.ContinueOnError)
	f.SetOutput(diagnostics)
	show := f.Bool("show", false, "print a new key without modifying files")
	prepare := f.Bool("prepare", false, "retain a new inactive key for staged deployment")
	activate := f.String("activate", "", "activate a retained key by its ID")
	if err := f.Parse(args[1:]); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if f.NArg() != 0 || (action == "generate" && (*prepare || *activate != "")) || (action == "rotate" && (*show || (*prepare && *activate != ""))) {
		return errors.New("invalid key command options")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if *show {
		key, err := newMasterKey()
		if err != nil {
			return err
		}
		_, err = fmt.Fprintln(out, key)
		return err
	}
	for _, name := range []string{"APP_KEY", "APP_PREVIOUS_KEYS"} {
		if _, ok := os.LookupEnv(name); ok {
			return fmt.Errorf("%s overrides .env; use key generate --show and manage the external secret", name)
		}
	}
	root, _, err := discover(project)
	if err != nil {
		return err
	}
	// Exclusive creation is a cross-platform, fail-fast project writer lock.
	lockPath := filepath.Join(root, ".hypercube-keys.lock")
	lock, err := os.OpenFile(lockPath, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return errors.New("key file is locked; inspect an interrupted operation before removing .hypercube-keys.lock")
	}
	defer func() { _ = lock.Close(); _ = os.Remove(lockPath) }()
	path := filepath.Join(root, ".env")
	data, err := readKeyFile(path)
	if errors.Is(err, os.ErrNotExist) {
		data, err = readKeyFile(filepath.Join(root, ".env.example"))
		if errors.Is(err, os.ErrNotExist) {
			data = nil
			err = nil
		}
	}
	if err != nil {
		return err
	}
	lines, values, err := keyAssignments(data)
	if err != nil {
		return err
	}
	current := values["APP_KEY"]
	previous := []string{}
	if raw, ok := values["APP_PREVIOUS_KEYS"]; ok {
		if err = json.Unmarshal([]byte(raw), &previous); err != nil || previous == nil {
			return errors.New("APP_PREVIOUS_KEYS must be a JSON array of keys")
		}
	}
	if len(previous) > 8 {
		return errors.New("APP_PREVIOUS_KEYS supports at most eight inactive keys")
	}
	seen := map[string]bool{}
	for i, key := range append([]string{current}, previous...) {
		if i == 0 && key == "" && action == "generate" {
			continue
		}
		if _, err = masterID(key); err != nil {
			return err
		}
		if seen[key] {
			return errors.New("duplicate application key")
		}
		seen[key] = true
	}
	result := ""
	if action == "generate" {
		if current != "" {
			return errors.New("APP_KEY already exists; use key rotate to retain it")
		}
		current, err = newMasterKey()
		result = "Generated application key"
	} else {
		if current == "" {
			return errors.New("APP_KEY is required before rotation")
		}
		if *activate != "" {
			index := -1
			for i, key := range previous {
				id, _ := masterID(key)
				if id == *activate {
					index = i
					break
				}
			}
			if index < 0 {
				return errors.New("activation key ID is not retained")
			}
			next := previous[index]
			previous = append(previous[:index], previous[index+1:]...)
			previous = append(previous, current)
			current = next
			result = "Activated application key " + *activate
		} else {
			if len(previous) == 8 {
				return errors.New("inactive key limit reached; retire unused keys before rotation")
			}
			var next string
			next, err = newMasterKey()
			if *prepare {
				previous = append(previous, next)
				id, _ := masterID(next)
				result = "Prepared application key " + id + "; deploy the expanded keyring to every instance before activation"
			} else {
				previous = append(previous, current)
				current = next
				result = "Rotated application key; restart all application processes with the updated keyring"
			}
		}
	}
	if err != nil {
		return err
	}
	encoded, _ := json.Marshal(previous)
	updated := replaceKeyAssignments(lines, map[string]string{"APP_KEY": current, "APP_PREVIOUS_KEYS": string(encoded)})
	if err = ctx.Err(); err != nil {
		return err
	}
	if err = writeKeyFile(path, []byte(updated)); err != nil {
		return err
	}
	_, err = fmt.Fprintln(out, result)
	return err
}

// newMasterKey returns a fresh canonical Base64-encoded 256-bit key.
func newMasterKey() (string, error) {
	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		return "", fmt.Errorf("generate application key: %w", err)
	}
	return base64.StdEncoding.EncodeToString(key), nil
}

// masterID validates key encoding and returns its stable, nonsecret fingerprint.
func masterID(encoded string) (string, error) {
	key, err := base64.StdEncoding.Strict().DecodeString(encoded)
	if err != nil || len(key) != 32 || base64.StdEncoding.EncodeToString(key) != encoded {
		return "", errors.New("application keys require canonical Base64-encoded 32-byte secrets")
	}
	sum := sha256.Sum256(key)
	return hex.EncodeToString(sum[:]), nil
}

// readKeyFile refuses symlinks and bounds dotenv input before reading it.
func readKeyFile(path string) ([]byte, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Size() > 1<<20 {
		return nil, errors.New("key configuration must be a regular file of at most 1 MiB")
	}
	return os.ReadFile(path)
}

// keyQuoteEnd finds an unescaped closing quote in a dotenv value fragment.
func keyQuoteEnd(value string, quote byte) int {
	for i := 0; i < len(value); i++ {
		if value[i] == '\\' && i+1 < len(value) {
			i++
			continue
		}
		if value[i] == quote {
			return i
		}
	}
	return -1
}

// keyLine splits a dotenv assignment and returns its value and original comment.
// The quote result lets callers preserve unrelated multiline assignments verbatim.
func keyLine(line string) (name, value, comment string, quote byte, err error) {
	trimmed := strings.TrimSpace(line)
	if trimmed == "" || strings.HasPrefix(trimmed, "#") {
		return
	}
	if fields := strings.Fields(trimmed); len(fields) > 1 && fields[0] == "export" {
		trimmed = strings.TrimSpace(strings.TrimPrefix(trimmed, "export"))
	}
	sep := strings.IndexAny(trimmed, "=:")
	if sep < 0 {
		return
	}
	name = strings.TrimSpace(trimmed[:sep])
	value = strings.TrimSpace(trimmed[sep+1:])
	if len(value) > 0 && (value[0] == '\'' || value[0] == '"') {
		quote = value[0]
		end := keyQuoteEnd(value[1:], quote)
		if end >= 0 {
			end++
		}
		if end < 0 {
			return
		}
		tail := value[end+1:]
		if rest := strings.TrimSpace(tail); rest != "" && !strings.HasPrefix(rest, "#") {
			err = errors.New("invalid key assignment suffix")
			return
		}
		if strings.TrimSpace(tail) != "" {
			comment = tail
		}
		value = value[:end+1]
		quote = 0
		if value[0] == '"' {
			value, err = strconv.Unquote(value)
		} else {
			value = value[1 : len(value)-1]
		}
		return
	}
	for i := range len(value) {
		if value[i] == '#' && (i == 0 || value[i-1] == ' ' || value[i-1] == '\t') {
			start := i
			for start > 0 && (value[start-1] == ' ' || value[start-1] == '\t') {
				start--
			}
			comment = value[start:]
			value = strings.TrimSpace(value[:start])
			break
		}
	}
	return
}

// keyAssignments reads managed single-line dotenv assignments without changing other text.
func keyAssignments(data []byte) ([]string, map[string]string, error) {
	lines := strings.Split(string(data), "\n")
	values := map[string]string{}
	var multiline byte
	for _, line := range lines {
		if multiline != 0 {
			if keyQuoteEnd(line, multiline) >= 0 {
				multiline = 0
			}
			continue
		}
		name, value, _, quote, err := keyLine(line)
		if name != "APP_KEY" && name != "APP_PREVIOUS_KEYS" {
			multiline = quote
			continue
		}
		if err != nil {
			return nil, nil, errors.New("invalid quoted key assignment")
		}
		if quote != 0 {
			return nil, nil, errors.New("managed keys require single-line assignments")
		}
		if _, ok := values[name]; ok {
			return nil, nil, errors.New("duplicate managed key assignment")
		}
		values[name] = value
	}
	return lines, values, nil
}

// replaceKeyAssignments preserves unrelated lines and managed inline comments.
func replaceKeyAssignments(lines []string, values map[string]string) string {
	found := map[string]bool{}
	var multiline byte
	for i, line := range lines {
		if multiline != 0 {
			if keyQuoteEnd(line, multiline) >= 0 {
				multiline = 0
			}
			continue
		}
		name, _, comment, quote, _ := keyLine(line)
		value, managed := values[name]
		if !managed {
			multiline = quote
			continue
		}
		if strings.HasPrefix(comment, "#") {
			comment = " " + comment
		}
		if strings.HasSuffix(line, "\r") {
			comment += "\r"
		}
		lines[i] = name + "=" + value + comment
		found[name] = true
	}
	result := strings.Join(lines, "\n")
	if result != "" && !strings.HasSuffix(result, "\n") {
		result += "\n"
	}
	for _, name := range []string{"APP_KEY", "APP_PREVIOUS_KEYS"} {
		if !found[name] {
			result += name + "=" + values[name] + "\n"
		}
	}
	return result
}

// writeKeyFile stages private bytes beside the destination and replaces it atomically.
func writeKeyFile(path string, data []byte) (err error) {
	file, err := os.CreateTemp(filepath.Dir(path), ".hypercube-key-*")
	if err != nil {
		return fmt.Errorf("stage key configuration: %w", err)
	}
	defer func() { _ = file.Close(); _ = os.Remove(file.Name()) }()
	if err = file.Chmod(0o600); err == nil {
		_, err = file.Write(data)
	}
	if err == nil {
		err = file.Sync()
	}
	if closeErr := file.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return fmt.Errorf("write key configuration: %w", err)
	}
	if info, e := os.Lstat(path); e == nil && !info.Mode().IsRegular() {
		return errors.New("key configuration target is not a regular file")
	}
	if err = os.Rename(file.Name(), path); err != nil {
		return fmt.Errorf("replace key configuration: %w", err)
	}
	if err = syncKeyDirectory(filepath.Dir(path)); err != nil {
		return fmt.Errorf("key configuration replaced but directory sync failed; inspect .env before retrying: %w", err)
	}
	return nil
}
