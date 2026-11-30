/*
   Copyright The containerd Authors.

   Licensed under the Apache License, Version 2.0 (the "License");
   you may not use this file except in compliance with the License.
   You may obtain a copy of the License at

       http://www.apache.org/licenses/LICENSE-2.0

   Unless required by applicable law or agreed to in writing, software
   distributed under the License is distributed on an "AS IS" BASIS,
   WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
   See the License for the specific language governing permissions and
   limitations under the License.
*/

package nri

import (
	"testing"

	runtimespec "github.com/opencontainers/runtime-spec/specs-go"
	"github.com/stretchr/testify/require"
	cri "k8s.io/cri-api/pkg/apis/runtime/v1"

	sstore "github.com/containerd/containerd/v2/internal/cri/store/sandbox"

	"github.com/containerd/nri/pkg/api"
)

func podConfig(nsOpts *cri.NamespaceOption) *cri.PodSandboxConfig {
	return &cri.PodSandboxConfig{
		Linux: &cri.LinuxPodSandboxConfig{
			SecurityContext: &cri.LinuxSandboxSecurityContext{
				NamespaceOptions: nsOpts,
			},
		},
	}
}

func containerConfig(nsOpts *cri.NamespaceOption) *cri.ContainerConfig {
	return &cri.ContainerConfig{
		Linux: &cri.LinuxContainerConfig{
			SecurityContext: &cri.LinuxContainerSecurityContext{
				NamespaceOptions: nsOpts,
			},
		},
	}
}

func specWithNamespaces(nss ...runtimespec.LinuxNamespace) *runtimespec.Spec {
	return &runtimespec.Spec{
		Linux: &runtimespec.Linux{
			Namespaces: nss,
		},
	}
}

func mode(infos []*api.LinuxNamespaceInfo, nsType string) api.NamespaceMode {
	for _, i := range infos {
		if i.GetType() == nsType {
			return i.GetMode()
		}
	}
	return api.NamespaceMode_NAMESPACE_UNKNOWN
}

func path(infos []*api.LinuxNamespaceInfo, nsType string) string {
	for _, i := range infos {
		if i.GetType() == nsType {
			return i.GetPath()
		}
	}
	return ""
}

func TestEffectivePodNamespaces(t *testing.T) {
	t.Run("pod namespaces", func(t *testing.T) {
		infos := effectivePodNamespaces(podConfig(&cri.NamespaceOption{}), nil, "")

		require.Equal(t, api.NamespaceMode_NAMESPACE_POD, mode(infos, api.NamespaceTypeNetwork))
		require.Equal(t, api.NamespaceMode_NAMESPACE_POD, mode(infos, api.NamespaceTypePID))
		require.Equal(t, api.NamespaceMode_NAMESPACE_POD, mode(infos, api.NamespaceTypeIPC))
		require.Equal(t, api.NamespaceMode_NAMESPACE_NODE, mode(infos, api.NamespaceTypeUser))
		require.Equal(t, api.NamespaceMode_NAMESPACE_UNKNOWN, mode(infos, api.NamespaceTypeCgroup),
			"a pod has no cgroup namespace entry")
	})

	t.Run("host namespaces", func(t *testing.T) {
		infos := effectivePodNamespaces(podConfig(&cri.NamespaceOption{
			Network: cri.NamespaceMode_NODE,
			Pid:     cri.NamespaceMode_NODE,
			Ipc:     cri.NamespaceMode_NODE,
		}), nil, "")

		require.Equal(t, api.NamespaceMode_NAMESPACE_NODE, mode(infos, api.NamespaceTypeNetwork))
		require.Equal(t, api.NamespaceMode_NAMESPACE_NODE, mode(infos, api.NamespaceTypePID))
		require.Equal(t, api.NamespaceMode_NAMESPACE_NODE, mode(infos, api.NamespaceTypeIPC))
	})

	t.Run("user namespace of the pod", func(t *testing.T) {
		infos := effectivePodNamespaces(podConfig(&cri.NamespaceOption{
			UsernsOptions: &cri.UserNamespace{Mode: cri.NamespaceMode_POD},
		}), nil, "")

		require.Equal(t, api.NamespaceMode_NAMESPACE_POD, mode(infos, api.NamespaceTypeUser))
	})

	t.Run("user namespace of the node", func(t *testing.T) {
		for _, nsOpts := range []*cri.NamespaceOption{
			{},
			{UsernsOptions: &cri.UserNamespace{Mode: cri.NamespaceMode_NODE}},
		} {
			infos := effectivePodNamespaces(podConfig(nsOpts), nil, "")
			require.Equal(t, api.NamespaceMode_NAMESPACE_NODE, mode(infos, api.NamespaceTypeUser))
		}
	})

	t.Run("paths from the spec", func(t *testing.T) {
		spec := specWithNamespaces(
			runtimespec.LinuxNamespace{Type: runtimespec.NetworkNamespace, Path: "/run/netns/x"},
			runtimespec.LinuxNamespace{Type: runtimespec.PIDNamespace},
		)
		infos := effectivePodNamespaces(podConfig(&cri.NamespaceOption{}), spec, "")

		require.Equal(t, "/run/netns/x", path(infos, api.NamespaceTypeNetwork))
		require.Equal(t, "", path(infos, api.NamespaceTypePID))
	})

	t.Run("network namespace path without a spec", func(t *testing.T) {
		infos := effectivePodNamespaces(podConfig(&cri.NamespaceOption{}), nil, "/run/netns/vm")

		require.Equal(t, "/run/netns/vm", path(infos, api.NamespaceTypeNetwork),
			"a sandbox without a spec still has a network namespace path")
		require.Equal(t, api.NamespaceMode_NAMESPACE_POD, mode(infos, api.NamespaceTypeNetwork))
	})

	t.Run("no configuration at all", func(t *testing.T) {
		infos := effectivePodNamespaces(nil, nil, "")
		require.Nil(t, infos, "a pod without a CRI config reports nothing")
	})
}

func TestEffectiveContainerNamespaces(t *testing.T) {
	podNsOpts := &cri.NamespaceOption{Network: cri.NamespaceMode_NODE}

	t.Run("namespaces of the pod", func(t *testing.T) {
		infos := effectiveContainerNamespaces(podConfig(podNsOpts),
			containerConfig(&cri.NamespaceOption{}), nil)

		require.Equal(t, api.NamespaceMode_NAMESPACE_NODE, mode(infos, api.NamespaceTypeNetwork),
			"a container of a pod on the host network is on the host network")
		require.Equal(t, api.NamespaceMode_NAMESPACE_POD, mode(infos, api.NamespaceTypeIPC))
		require.Equal(t, api.NamespaceMode_NAMESPACE_NODE, mode(infos, api.NamespaceTypeUser))
	})

	t.Run("pid namespace modes", func(t *testing.T) {
		for _, tc := range []struct {
			name     string
			nsOpts   *cri.NamespaceOption
			expected api.NamespaceMode
			targetID string
		}{
			{"shared with the pod", &cri.NamespaceOption{Pid: cri.NamespaceMode_POD}, api.NamespaceMode_NAMESPACE_POD, ""},
			{"private", &cri.NamespaceOption{Pid: cri.NamespaceMode_CONTAINER}, api.NamespaceMode_NAMESPACE_CONTAINER, ""},
			{"of the node", &cri.NamespaceOption{Pid: cri.NamespaceMode_NODE}, api.NamespaceMode_NAMESPACE_NODE, ""},
			{
				"of another container",
				&cri.NamespaceOption{Pid: cri.NamespaceMode_TARGET, TargetId: "ctr0"},
				api.NamespaceMode_NAMESPACE_TARGET,
				"ctr0",
			},
		} {
			t.Run(tc.name, func(t *testing.T) {
				infos := effectiveContainerNamespaces(podConfig(podNsOpts),
					containerConfig(tc.nsOpts), nil)

				require.Equal(t, tc.expected, mode(infos, api.NamespaceTypePID))
				for _, i := range infos {
					if i.GetType() == api.NamespaceTypePID {
						require.Equal(t, tc.targetID, i.GetTargetId())
					}
				}
			})
		}
	})

	t.Run("cgroup namespace from the CRI request", func(t *testing.T) {
		for _, tc := range []struct {
			criMode  cri.NamespaceMode
			expected api.NamespaceMode
		}{
			{cri.NamespaceMode_CONTAINER, api.NamespaceMode_NAMESPACE_CONTAINER},
			{cri.NamespaceMode_NODE, api.NamespaceMode_NAMESPACE_NODE},
		} {
			infos := effectiveContainerNamespaces(podConfig(podNsOpts),
				containerConfig(&cri.NamespaceOption{
					CgroupnsOptions: &cri.CgroupNamespace{Mode: tc.criMode},
				}), nil)

			require.Equal(t, tc.expected, mode(infos, api.NamespaceTypeCgroup))
		}
	})

	t.Run("cgroup namespace from the spec", func(t *testing.T) {
		withCgroupns := specWithNamespaces(
			runtimespec.LinuxNamespace{Type: runtimespec.CgroupNamespace},
		)
		infos := effectiveContainerNamespaces(podConfig(podNsOpts),
			containerConfig(&cri.NamespaceOption{}), withCgroupns)
		require.Equal(t, api.NamespaceMode_NAMESPACE_CONTAINER, mode(infos, api.NamespaceTypeCgroup))

		infos = effectiveContainerNamespaces(podConfig(podNsOpts),
			containerConfig(&cri.NamespaceOption{}), specWithNamespaces())
		require.Equal(t, api.NamespaceMode_NAMESPACE_NODE, mode(infos, api.NamespaceTypeCgroup))
	})

	t.Run("paths from the spec", func(t *testing.T) {
		spec := specWithNamespaces(
			runtimespec.LinuxNamespace{Type: runtimespec.NetworkNamespace, Path: "/proc/1234/ns/net"},
			runtimespec.LinuxNamespace{Type: runtimespec.PIDNamespace, Path: "/proc/1234/ns/pid"},
		)
		infos := effectiveContainerNamespaces(podConfig(podNsOpts),
			containerConfig(&cri.NamespaceOption{}), spec)

		require.Equal(t, "/proc/1234/ns/net", path(infos, api.NamespaceTypeNetwork))
		require.Equal(t, "/proc/1234/ns/pid", path(infos, api.NamespaceTypePID))
	})

	t.Run("without a pod config", func(t *testing.T) {
		require.Nil(t, effectiveContainerNamespaces(nil, containerConfig(&cri.NamespaceOption{}), nil),
			"a container whose pod config is unknown reports nothing")
	})
}

func TestUsernsIDMappings(t *testing.T) {
	t.Run("mappings of a user namespace", func(t *testing.T) {
		uids, gids := usernsIDMappings(podConfig(&cri.NamespaceOption{
			UsernsOptions: &cri.UserNamespace{
				Mode: cri.NamespaceMode_POD,
				Uids: []*cri.IDMapping{{HostId: 65536, ContainerId: 0, Length: 65536}},
				Gids: []*cri.IDMapping{{HostId: 65536, ContainerId: 0, Length: 65536}},
			},
		}))

		require.Equal(t, []*api.LinuxIDMapping{
			{HostId: 65536, ContainerId: 0, Length: 65536},
		}, uids)
		require.Equal(t, []*api.LinuxIDMapping{
			{HostId: 65536, ContainerId: 0, Length: 65536},
		}, gids)
	})

	t.Run("no user namespace", func(t *testing.T) {
		uids, gids := usernsIDMappings(podConfig(&cri.NamespaceOption{}))
		require.Nil(t, uids)
		require.Nil(t, gids)
	})
}

func TestCRIPodSandboxGetEffectiveNamespaces(t *testing.T) {
	t.Run("nil Sandbox", func(t *testing.T) {
		pod := &criPodSandbox{Sandbox: nil}

		require.Nil(t, pod.GetEffectiveNamespaces())
		require.Nil(t, pod.GetUidMappings())
		require.Nil(t, pod.GetGidMappings())
	})

	t.Run("host network sandbox", func(t *testing.T) {
		pod := &criPodSandbox{
			Sandbox: &sstore.Sandbox{
				Metadata: sstore.Metadata{
					Config: podConfig(&cri.NamespaceOption{
						Network: cri.NamespaceMode_NODE,
						UsernsOptions: &cri.UserNamespace{
							Mode: cri.NamespaceMode_POD,
							Uids: []*cri.IDMapping{{HostId: 65536, Length: 65536}},
							Gids: []*cri.IDMapping{{HostId: 65536, Length: 65536}},
						},
					}),
				},
			},
			spec: &runtimespec.Spec{},
		}

		infos := pod.GetEffectiveNamespaces()
		require.Equal(t, api.NamespaceMode_NAMESPACE_NODE, mode(infos, api.NamespaceTypeNetwork))
		require.Equal(t, api.NamespaceMode_NAMESPACE_POD, mode(infos, api.NamespaceTypeUser))
		require.Len(t, pod.GetUidMappings(), 1)
		require.Len(t, pod.GetGidMappings(), 1)
	})
}

func TestCRIContainerGetEffectiveNamespaces(t *testing.T) {
	t.Run("without a pod", func(t *testing.T) {
		ctr := &criContainer{spec: &runtimespec.Spec{}}
		require.Nil(t, ctr.GetEffectiveNamespaces())
	})
}
