//go:build !darwin && !linux

package store

func cloneFile(src, dst string) (usedCoW bool, err error) {
	if err := copyFileStream(src, dst); err != nil {
		return false, err
	}
	return false, nil
}
