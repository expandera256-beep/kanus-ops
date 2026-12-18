package main

func hReadLaunch(h *rootHandle, root, path string) ([]byte, error) {
	return readLaunchManifestAt(h, root, path)
}
