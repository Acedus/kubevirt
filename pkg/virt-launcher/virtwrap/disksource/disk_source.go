/*
 * This file is part of the KubeVirt project
 *
 * Licensed under the Apache License, Version 2.0 (the "License");
 * you may not use this file except in compliance with the License.
 * You may obtain a copy of the License at
 *
 *     http://www.apache.org/licenses/LICENSE-2.0
 *
 * Unless required by applicable law or agreed to in writing, software
 * distributed under the License is distributed on an "AS IS" BASIS,
 * WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
 * See the License for the specific language governing permissions and
 * limitations under the License.
 *
 * Copyright The KubeVirt Authors.
 *
 */

package disksource

import (
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"syscall"

	v1 "kubevirt.io/api/core/v1"

	"kubevirt.io/kubevirt/pkg/storage/disksize"
	"kubevirt.io/kubevirt/pkg/virt-launcher/virtwrap/api"
)

type ResolvedDiskSource struct {
	sourcePath     string
	backendPath    string
	backendIsBlock bool
	hasOverlay     bool

	capacity           *int64
	filesystemOverhead *v1.Percent
}

func Resolve(d api.Disk) ResolvedDiskSource {
	rds := ResolvedDiskSource{
		capacity:           d.Capacity,
		filesystemOverhead: d.FilesystemOverhead,
	}
	if d.Source.Dev != "" {
		rds.sourcePath = d.Source.Dev
		rds.backendPath = d.Source.Dev
		rds.backendIsBlock = true
	}
	if d.Source.File != "" {
		rds.sourcePath = d.Source.File
		rds.backendPath = d.Source.File
		rds.backendIsBlock = false
	}
	if d.Source.DataStore != nil && d.Source.DataStore.Source != nil {
		rds.hasOverlay = true
		if d.Source.DataStore.Source.Dev != "" {
			rds.backendPath = d.Source.DataStore.Source.Dev
			rds.backendIsBlock = true
		}
		if d.Source.DataStore.Source.File != "" {
			rds.backendPath = d.Source.DataStore.Source.File
			rds.backendIsBlock = false
		}
	}
	return rds
}

func (rds ResolvedDiskSource) SourcePath() string {
	return rds.sourcePath
}

func (rds ResolvedDiskSource) BackendPath() string {
	return rds.backendPath
}

func (rds ResolvedDiskSource) BackendIsBlock() bool {
	return rds.backendIsBlock
}

func (rds ResolvedDiskSource) HasOverlay() bool {
	return rds.hasOverlay
}

func (rds ResolvedDiskSource) IsHotplugDisk() bool {
	return strings.HasPrefix(rds.backendPath, v1.HotplugDiskDir)
}

func (rds ResolvedDiskSource) IsHotplugOrEmpty() bool {
	return rds.IsHotplugDisk() || rds.backendPath == ""
}

// Size returns the size the backend allows the disk to have.
func (rds ResolvedDiskSource) Size() (int64, error) {
	if rds.backendIsBlock {
		return deviceSize(rds.backendPath)
	}
	return rds.imageSizeLimit()
}

func (rds ResolvedDiskSource) imageSizeLimit() (int64, error) {
	if rds.capacity == nil {
		return 0, fmt.Errorf("no capacity for %s", rds.backendPath)
	}
	if rds.filesystemOverhead == nil {
		return 0, fmt.Errorf("no filesystem overhead for %s", rds.backendPath)
	}
	overhead, err := strconv.ParseFloat(string(*rds.filesystemOverhead), 64)
	if err != nil {
		return 0, fmt.Errorf("failed to parse filesystem overhead: %w", err)
	}
	if overhead < 0 || overhead > 1 {
		return 0, fmt.Errorf("invalid filesystem overhead %f (must be between 0 and 1)", overhead)
	}

	available := *rds.capacity
	if usable, err := usableSize(rds.backendPath); err == nil {
		available = min(usable, available)
	}
	size := disksize.AlignImageSizeTo1MiB(int64((1-overhead)*float64(available)), nil)
	if size == 0 {
		return 0, fmt.Errorf("the volume of %s is too small for an image", rds.backendPath)
	}
	return size, nil
}

func deviceSize(path string) (int64, error) {
	device, err := os.Open(path)
	if err != nil {
		return 0, err
	}
	defer device.Close()
	return device.Seek(0, io.SeekEnd)
}

func usableSize(path string) (int64, error) {
	var statfs syscall.Statfs_t
	if err := syscall.Statfs(path, &statfs); err != nil {
		return 0, err
	}
	var stat syscall.Stat_t
	if err := syscall.Stat(path, &stat); err != nil {
		return 0, err
	}
	return stat.Blocks*syscall.S_BLKSIZE + int64(statfs.Bavail)*int64(statfs.Bsize), nil
}
