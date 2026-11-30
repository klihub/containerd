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
	runtimespec "github.com/opencontainers/runtime-spec/specs-go"
	cri "k8s.io/cri-api/pkg/apis/runtime/v1"

	"github.com/containerd/nri/pkg/api"
)

func effectivePodNamespaces(cfg *cri.PodSandboxConfig, spec *runtimespec.Spec, netnsPath string) []*api.LinuxNamespaceInfo {
	if cfg == nil {
		return nil
	}

	nsOpts := cfg.GetLinux().GetSecurityContext().GetNamespaceOptions()

	network := namespaceInfo(api.NamespaceTypeNetwork, podNamespaceMode(nsOpts.GetNetwork()), spec)
	if network.Path == "" {
		network.Path = netnsPath
	}

	return []*api.LinuxNamespaceInfo{
		network,
		namespaceInfo(api.NamespaceTypePID, podNamespaceMode(nsOpts.GetPid()), spec),
		namespaceInfo(api.NamespaceTypeIPC, podNamespaceMode(nsOpts.GetIpc()), spec),
		namespaceInfo(api.NamespaceTypeUser, usernsMode(nsOpts), spec),
	}
}

func effectiveContainerNamespaces(podCfg *cri.PodSandboxConfig, ctrCfg *cri.ContainerConfig, spec *runtimespec.Spec) []*api.LinuxNamespaceInfo {
	if podCfg == nil {
		return nil
	}

	var (
		podNsOpts = podCfg.GetLinux().GetSecurityContext().GetNamespaceOptions()
		ctrNsOpts = ctrCfg.GetLinux().GetSecurityContext().GetNamespaceOptions()
	)

	pid := namespaceInfo(api.NamespaceTypePID, containerPidMode(ctrNsOpts.GetPid()), spec)
	if pid.Mode == api.NamespaceMode_NAMESPACE_TARGET {
		pid.TargetId = ctrNsOpts.GetTargetId()
	}

	// A container always uses the network, ipc and user namespaces of its pod.
	return []*api.LinuxNamespaceInfo{
		namespaceInfo(api.NamespaceTypeNetwork, podNamespaceMode(podNsOpts.GetNetwork()), spec),
		pid,
		namespaceInfo(api.NamespaceTypeIPC, podNamespaceMode(podNsOpts.GetIpc()), spec),
		namespaceInfo(api.NamespaceTypeUser, usernsMode(podNsOpts), spec),
		namespaceInfo(api.NamespaceTypeCgroup, containerCgroupMode(ctrNsOpts, spec), spec),
	}
}

func usernsIDMappings(cfg *cri.PodSandboxConfig) ([]*api.LinuxIDMapping, []*api.LinuxIDMapping) {
	usernsOpts := cfg.GetLinux().GetSecurityContext().GetNamespaceOptions().GetUsernsOptions()
	if usernsOpts == nil || usernsOpts.GetMode() != cri.NamespaceMode_POD {
		return nil, nil
	}

	return fromCRIIDMappings(usernsOpts.GetUids()), fromCRIIDMappings(usernsOpts.GetGids())
}

func fromCRIIDMappings(mappings []*cri.IDMapping) []*api.LinuxIDMapping {
	var idMappings []*api.LinuxIDMapping
	for _, m := range mappings {
		idMappings = append(idMappings, &api.LinuxIDMapping{
			HostId:      m.GetHostId(),
			ContainerId: m.GetContainerId(),
			Length:      m.GetLength(),
		})
	}
	return idMappings
}

func namespaceInfo(nsType string, mode api.NamespaceMode, spec *runtimespec.Spec) *api.LinuxNamespaceInfo {
	return &api.LinuxNamespaceInfo{
		Type: nsType,
		Path: specNamespacePath(spec, nsType),
		Mode: mode,
	}
}

func podNamespaceMode(mode cri.NamespaceMode) api.NamespaceMode {
	if mode == cri.NamespaceMode_NODE {
		return api.NamespaceMode_NAMESPACE_NODE
	}
	return api.NamespaceMode_NAMESPACE_POD
}

func containerPidMode(mode cri.NamespaceMode) api.NamespaceMode {
	switch mode {
	case cri.NamespaceMode_NODE:
		return api.NamespaceMode_NAMESPACE_NODE
	case cri.NamespaceMode_CONTAINER:
		return api.NamespaceMode_NAMESPACE_CONTAINER
	case cri.NamespaceMode_TARGET:
		return api.NamespaceMode_NAMESPACE_TARGET
	}
	return api.NamespaceMode_NAMESPACE_POD
}

func containerCgroupMode(nsOpts *cri.NamespaceOption, spec *runtimespec.Spec) api.NamespaceMode {
	switch nsOpts.GetCgroupnsOptions().GetMode() {
	case cri.NamespaceMode_CONTAINER:
		return api.NamespaceMode_NAMESPACE_CONTAINER
	case cri.NamespaceMode_NODE:
		return api.NamespaceMode_NAMESPACE_NODE
	}

	if specHasNamespace(spec, api.NamespaceTypeCgroup) {
		return api.NamespaceMode_NAMESPACE_CONTAINER
	}
	return api.NamespaceMode_NAMESPACE_NODE
}

func usernsMode(nsOpts *cri.NamespaceOption) api.NamespaceMode {
	usernsOpts := nsOpts.GetUsernsOptions()
	if usernsOpts == nil {
		return api.NamespaceMode_NAMESPACE_NODE
	}
	if usernsOpts.GetMode() == cri.NamespaceMode_POD {
		return api.NamespaceMode_NAMESPACE_POD
	}
	return api.NamespaceMode_NAMESPACE_NODE
}

func specNamespace(spec *runtimespec.Spec, nsType string) (runtimespec.LinuxNamespace, bool) {
	if spec == nil || spec.Linux == nil {
		return runtimespec.LinuxNamespace{}, false
	}
	for _, ns := range spec.Linux.Namespaces {
		if string(ns.Type) == nsType {
			return ns, true
		}
	}
	return runtimespec.LinuxNamespace{}, false
}

func specNamespacePath(spec *runtimespec.Spec, nsType string) string {
	ns, _ := specNamespace(spec, nsType)
	return ns.Path
}

func specHasNamespace(spec *runtimespec.Spec, nsType string) bool {
	_, ok := specNamespace(spec, nsType)
	return ok
}
