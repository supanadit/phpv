//go:build windows

package disk

import "golang.org/x/sys/windows"

// FreeDiskBytes returns the free bytes on the filesystem containing path.
func (r *DoctorRepository) FreeDiskBytes(path string) (uint64, error) {
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return 0, err
	}
	var freeBytesAvailable uint64
	if err := windows.GetDiskFreeSpaceEx(p, &freeBytesAvailable, nil, nil); err != nil {
		return 0, err
	}
	return freeBytesAvailable, nil
}
