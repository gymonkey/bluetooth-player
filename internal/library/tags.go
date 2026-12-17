package library

import (
	"os"

	"github.com/dhowden/tag"
)

// readTags 读取文件的 ID3/元数据标签。
func readTags(path string) (tag.Metadata, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return tag.ReadFrom(f)
}

// readPicture 读取内嵌封面。
func readPicture(path string) (*tag.Picture, error) {
	m, err := readTags(path)
	if err != nil {
		return nil, err
	}
	return m.Picture(), nil
}
