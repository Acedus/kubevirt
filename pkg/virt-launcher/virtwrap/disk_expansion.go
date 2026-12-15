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

package virtwrap

import (
	"errors"
	"fmt"
	"os"

	"libvirt.org/go/libvirt"

	v1 "kubevirt.io/api/core/v1"
	"kubevirt.io/client-go/log"

	"kubevirt.io/kubevirt/pkg/virt-launcher/virtwrap/api"
	"kubevirt.io/kubevirt/pkg/virt-launcher/virtwrap/cli"
	"kubevirt.io/kubevirt/pkg/virt-launcher/virtwrap/disksource"
)

func (l *LibvirtDomainManager) expandDisksOnline(dom cli.VirDomain, domain *api.Domain, vmi *v1.VirtualMachineInstance) {
	logger := log.Log.Object(vmi)
	for _, disk := range domain.Spec.Devices.Disks {
		name := disk.Alias.GetName()
		if !isPVCBacked(name, vmi) || disk.Capacity == nil {
			continue
		}
		capacity := *disk.Capacity
		if reconciled, seen := l.guestDiskSizes[name]; seen && reconciled >= capacity {
			continue
		}
		ds := disksource.Resolve(disk)
		if _, err := os.Stat(ds.BackendPath()); errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err := expandDisk(dom, ds); err != nil {
			logger.Reason(err).Errorf("failed to expand disk %s", name)
			continue
		}
		l.guestDiskSizes[name] = capacity
	}
}

func expandDisk(dom cli.VirDomain, ds disksource.ResolvedDiskSource) error {
	size, err := ds.Size()
	if err != nil {
		return err
	}
	info, err := dom.GetBlockInfo(ds.SourcePath(), 0)
	if err != nil {
		return err
	}
	if info.Capacity == 0 {
		return fmt.Errorf("libvirt reports no capacity for %s", ds.SourcePath())
	}
	if info.Capacity >= uint64(size) {
		return nil
	}
	return dom.BlockResize(ds.SourcePath(), uint64(size), libvirt.DOMAIN_BLOCK_RESIZE_BYTES)
}
