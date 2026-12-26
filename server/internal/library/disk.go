package library

import "syscall"

// Disk décrit la place sur un disque, en octets.
type Disk struct {
	Total int64 `json:"total"`
	Free  int64 `json:"free"`
}

func DiskUsage(path string) (Disk, error) {
	var st syscall.Statfs_t
	if err := syscall.Statfs(path, &st); err != nil {
		return Disk{}, err
	}
	block := int64(st.Bsize)
	return Disk{Total: int64(st.Blocks) * block, Free: int64(st.Bavail) * block}, nil
}

func (m *Manager) checkSpace(size int64) error {
	d, err := DiskUsage(m.root)
	if err != nil {
		return err
	}
	if d.Free < size+reserve {
		return ErrDiskFull
	}
	return nil
}
