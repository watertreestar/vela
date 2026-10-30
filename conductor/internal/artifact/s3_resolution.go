package artifact

import (
	"fmt"
	"path"

	"github.com/minio/minio-go/v7"
)

// uniqueS3Match is discovery only: modification time is not a version selector.
// The caller must cancel the listing context when this returns early.
func uniqueS3Match(items <-chan minio.ObjectInfo, pattern string) (minio.ObjectInfo, error) {
	var selected minio.ObjectInfo
	found := false
	for item := range items {
		if item.Err != nil {
			return minio.ObjectInfo{}, item.Err
		}
		matched, err := path.Match(pattern, item.Key)
		if err != nil {
			return minio.ObjectInfo{}, err
		}
		if !matched {
			continue
		}
		if found {
			return minio.ObjectInfo{}, fmt.Errorf("ambiguous artifact wildcard %q: use an exact object key", pattern)
		}
		selected, found = item, true
	}
	if !found {
		return minio.ObjectInfo{}, fmt.Errorf("artifact wildcard did not match: %s", pattern)
	}
	return selected, nil
}
