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
	"fmt"
	"os"
	"path/filepath"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"go.uber.org/mock/gomock"
	"libvirt.org/go/libvirt"

	v1 "kubevirt.io/api/core/v1"
	api2 "kubevirt.io/client-go/api"

	"kubevirt.io/kubevirt/pkg/virt-launcher/virtwrap/api"
	"kubevirt.io/kubevirt/pkg/virt-launcher/virtwrap/testing"
)

const nonExistingFilePath = "/disks/disk.img"

var _ = Describe("expandDisksOnline", func() {
	var (
		ctrl        *gomock.Controller
		mockLibvirt *testing.Libvirt
		manager     *LibvirtDomainManager
		devicePath  string
		imagePath   string
	)

	const gb = 1024 * 1024 * 1024

	pvcBackedVMI := func(diskName string) *v1.VirtualMachineInstance {
		vmi := api2.NewMinimalVMI("test-vmi")
		vmi.Status.VolumeStatus = []v1.VolumeStatus{
			{
				Name:                      diskName,
				PersistentVolumeClaimInfo: &v1.PersistentVolumeClaimInfo{},
			},
		}
		return vmi
	}

	BeforeEach(func() {
		ctrl = gomock.NewController(GinkgoT())
		mockLibvirt = testing.NewLibvirt(ctrl)
		manager = &LibvirtDomainManager{
			guestDiskSizes: map[string]int64{},
		}
		devicePath = filepath.Join(GinkgoT().TempDir(), "device")
		Expect(os.WriteFile(devicePath, nil, 0o600)).To(Succeed())
		Expect(os.Truncate(devicePath, 2*gb)).To(Succeed())
		imagePath = filepath.Join(GinkgoT().TempDir(), "disk.img")
		Expect(os.WriteFile(imagePath, nil, 0o600)).To(Succeed())
	})

	It("should not resize a disk that has its volume's size on first sync", func() {
		capacity := int64(2 * gb)
		domain := &api.Domain{
			Spec: api.DomainSpec{
				Devices: api.Devices{
					Disks: []api.Disk{{
						Source:   api.DiskSource{Dev: devicePath},
						Alias:    api.NewUserDefinedAlias("disk0"),
						Capacity: &capacity,
					}},
				},
			},
		}
		vmi := pvcBackedVMI("disk0")

		mockLibvirt.DomainEXPECT().GetBlockInfo(devicePath, uint32(0)).
			Return(&libvirt.DomainBlockInfo{Capacity: 2 * gb}, nil)

		manager.expandDisksOnline(mockLibvirt.VirtDomain, domain, vmi)

		Expect(manager.guestDiskSizes["disk0"]).To(Equal(capacity))
	})

	It("should resize a disk that is smaller than its volume on first sync", func() {
		capacity := int64(2 * gb)
		domain := &api.Domain{
			Spec: api.DomainSpec{
				Devices: api.Devices{
					Disks: []api.Disk{{
						Source:   api.DiskSource{Dev: devicePath},
						Alias:    api.NewUserDefinedAlias("disk0"),
						Capacity: &capacity,
					}},
				},
			},
		}
		vmi := pvcBackedVMI("disk0")

		mockLibvirt.DomainEXPECT().GetBlockInfo(devicePath, uint32(0)).
			Return(&libvirt.DomainBlockInfo{Capacity: 1 * gb}, nil)
		mockLibvirt.DomainEXPECT().BlockResize(devicePath, uint64(2*gb), libvirt.DOMAIN_BLOCK_RESIZE_BYTES).Return(nil)

		manager.expandDisksOnline(mockLibvirt.VirtDomain, domain, vmi)

		Expect(manager.guestDiskSizes["disk0"]).To(Equal(capacity))
	})

	It("should not call BlockResize when capacity unchanged", func() {
		capacity := int64(2 * gb)
		manager.guestDiskSizes["disk0"] = capacity

		domain := &api.Domain{
			Spec: api.DomainSpec{
				Devices: api.Devices{
					Disks: []api.Disk{{
						Source:   api.DiskSource{Dev: devicePath},
						Alias:    api.NewUserDefinedAlias("disk0"),
						Capacity: &capacity,
					}},
				},
			},
		}
		vmi := pvcBackedVMI("disk0")

		manager.expandDisksOnline(mockLibvirt.VirtDomain, domain, vmi)
	})

	It("should resize a block-backed disk to the size of its device, not of its volume", func() {
		oldCapacity := int64(1 * gb)
		newCapacity := int64(2*gb + 16<<20)
		manager.guestDiskSizes["disk0"] = oldCapacity

		domain := &api.Domain{
			Spec: api.DomainSpec{
				Devices: api.Devices{
					Disks: []api.Disk{{
						Source:   api.DiskSource{Dev: devicePath},
						Alias:    api.NewUserDefinedAlias("disk0"),
						Capacity: &newCapacity,
					}},
				},
			},
		}
		vmi := pvcBackedVMI("disk0")

		mockLibvirt.DomainEXPECT().GetBlockInfo(devicePath, uint32(0)).
			Return(&libvirt.DomainBlockInfo{Capacity: 1 * gb}, nil)
		mockLibvirt.DomainEXPECT().BlockResize(devicePath, uint64(2*gb), libvirt.DOMAIN_BLOCK_RESIZE_BYTES).Return(nil)

		manager.expandDisksOnline(mockLibvirt.VirtDomain, domain, vmi)

		Expect(manager.guestDiskSizes["disk0"]).To(Equal(newCapacity))
	})

	It("should not resize a disk that already has its volume's size when capacity changes", func() {
		oldCapacity := int64(1 * gb)
		newCapacity := int64(2 * gb)
		manager.guestDiskSizes["disk0"] = oldCapacity

		domain := &api.Domain{
			Spec: api.DomainSpec{
				Devices: api.Devices{
					Disks: []api.Disk{{
						Source:   api.DiskSource{Dev: devicePath},
						Alias:    api.NewUserDefinedAlias("disk0"),
						Capacity: &newCapacity,
					}},
				},
			},
		}
		vmi := pvcBackedVMI("disk0")

		mockLibvirt.DomainEXPECT().GetBlockInfo(devicePath, uint32(0)).
			Return(&libvirt.DomainBlockInfo{Capacity: 2 * gb}, nil)

		manager.expandDisksOnline(mockLibvirt.VirtDomain, domain, vmi)

		Expect(manager.guestDiskSizes["disk0"]).To(Equal(newCapacity))
	})

	It("should not call BlockResize when capacity decreases", func() {
		oldCapacity := int64(2 * gb)
		newCapacity := int64(1 * gb)
		manager.guestDiskSizes["disk0"] = oldCapacity

		domain := &api.Domain{
			Spec: api.DomainSpec{
				Devices: api.Devices{
					Disks: []api.Disk{{
						Source:   api.DiskSource{Dev: devicePath},
						Alias:    api.NewUserDefinedAlias("disk0"),
						Capacity: &newCapacity,
					}},
				},
			},
		}
		vmi := pvcBackedVMI("disk0")

		manager.expandDisksOnline(mockLibvirt.VirtDomain, domain, vmi)

		Expect(manager.guestDiskSizes["disk0"]).To(Equal(oldCapacity))
	})

	It("should not update map when BlockResize fails", func() {
		oldCapacity := int64(1 * gb)
		newCapacity := int64(2 * gb)
		manager.guestDiskSizes["disk0"] = oldCapacity

		domain := &api.Domain{
			Spec: api.DomainSpec{
				Devices: api.Devices{
					Disks: []api.Disk{{
						Source:   api.DiskSource{Dev: devicePath},
						Alias:    api.NewUserDefinedAlias("disk0"),
						Capacity: &newCapacity,
					}},
				},
			},
		}
		vmi := pvcBackedVMI("disk0")

		mockLibvirt.DomainEXPECT().GetBlockInfo(devicePath, uint32(0)).
			Return(&libvirt.DomainBlockInfo{Capacity: 1 * gb}, nil)
		mockLibvirt.DomainEXPECT().BlockResize(gomock.Any(), gomock.Any(), gomock.Any()).
			Times(1).Return(fmt.Errorf("resize failed"))

		manager.expandDisksOnline(mockLibvirt.VirtDomain, domain, vmi)

		Expect(manager.guestDiskSizes["disk0"]).To(Equal(oldCapacity))
	})

	It("should not shrink a file-backed disk", func() {
		capacity := int64(42 * gb)
		domain := &api.Domain{
			Spec: api.DomainSpec{
				Devices: api.Devices{
					Disks: []api.Disk{{
						FilesystemOverhead: new(v1.Percent("0.05")),
						Capacity:           &capacity,
						Source:             api.DiskSource{File: imagePath},
						Alias:              api.NewUserDefinedAlias("disk0"),
					}},
				},
			},
		}
		vmi := pvcBackedVMI("disk0")

		mockLibvirt.DomainEXPECT().GetBlockInfo(imagePath, uint32(0)).
			Return(&libvirt.DomainBlockInfo{Capacity: uint64(capacity)}, nil)

		manager.expandDisksOnline(mockLibvirt.VirtDomain, domain, vmi)

		Expect(manager.guestDiskSizes["disk0"]).To(Equal(capacity))
	})

	It("should resize a file-backed disk that is smaller than its volume allows", func() {
		capacity := int64(42 * gb)
		domain := &api.Domain{
			Spec: api.DomainSpec{
				Devices: api.Devices{
					Disks: []api.Disk{{
						FilesystemOverhead: new(v1.Percent("0.05")),
						Capacity:           &capacity,
						Source:             api.DiskSource{File: imagePath},
						Alias:              api.NewUserDefinedAlias("disk0"),
					}},
				},
			},
		}
		vmi := pvcBackedVMI("disk0")

		mockLibvirt.DomainEXPECT().GetBlockInfo(imagePath, uint32(0)).
			Return(&libvirt.DomainBlockInfo{Capacity: 1}, nil)
		mockLibvirt.DomainEXPECT().BlockResize(imagePath, gomock.Not(uint64(0)), libvirt.DOMAIN_BLOCK_RESIZE_BYTES).Return(nil)

		manager.expandDisksOnline(mockLibvirt.VirtDomain, domain, vmi)

		Expect(manager.guestDiskSizes["disk0"]).To(Equal(capacity))
	})

	It("should leave a disk whose backing is not there yet for a later sync", func() {
		capacity := int64(2 * gb)
		domain := &api.Domain{
			Spec: api.DomainSpec{
				Devices: api.Devices{
					Disks: []api.Disk{{
						FilesystemOverhead: new(v1.Percent("0.05")),
						Capacity:           &capacity,
						Source:             api.DiskSource{File: nonExistingFilePath},
						Alias:              api.NewUserDefinedAlias("disk0"),
					}},
				},
			},
		}
		vmi := pvcBackedVMI("disk0")

		manager.expandDisksOnline(mockLibvirt.VirtDomain, domain, vmi)

		Expect(manager.guestDiskSizes).ToNot(HaveKey("disk0"))
	})

	It("should skip disks without PVC backing", func() {
		capacity := int64(2 * gb)
		domain := &api.Domain{
			Spec: api.DomainSpec{
				Devices: api.Devices{
					Disks: []api.Disk{{
						Source:   api.DiskSource{Dev: devicePath},
						Alias:    api.NewUserDefinedAlias("disk0"),
						Capacity: &capacity,
					}},
				},
			},
		}
		vmi := api2.NewMinimalVMI("test-vmi")

		manager.expandDisksOnline(mockLibvirt.VirtDomain, domain, vmi)

		Expect(manager.guestDiskSizes).To(BeEmpty())
	})

	It("should skip disks without capacity", func() {
		domain := &api.Domain{
			Spec: api.DomainSpec{
				Devices: api.Devices{
					Disks: []api.Disk{{
						Source: api.DiskSource{Dev: devicePath},
						Alias:  api.NewUserDefinedAlias("disk0"),
					}},
				},
			},
		}
		vmi := pvcBackedVMI("disk0")

		manager.expandDisksOnline(mockLibvirt.VirtDomain, domain, vmi)

		Expect(manager.guestDiskSizes).To(BeEmpty())
	})
})
