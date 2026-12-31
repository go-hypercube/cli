package cli

// syncKeyDirectory leaves Windows replacement durability to the filesystem.
// Windows does not support syncing directory handles with os.File.Sync.
func syncKeyDirectory(string) error { return nil }
