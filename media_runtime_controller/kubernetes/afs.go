package kubernetes

import (
	"context"
	"fmt"
	"reflect"
	"strconv"

	core "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	contract "media_agent/hertz_infra/agentworkload"
)

func (r *Reconciler) reconcileAFS(ctx context.Context, cr *unstructured.Unstructured, s contract.Spec) error {
	claim, e := r.API.CoreV1().PersistentVolumeClaims(s.Namespace).Get(ctx, s.AFS.StorageClaim, metav1.GetOptions{})
	if e != nil {
		return e
	}
	shared := false
	for _, access := range claim.Spec.AccessModes {
		if access == core.ReadWriteMany {
			shared = true
		}
	}
	if !shared || claim.Name == s.ClaimName {
		return contract.ErrInvalid
	}
	n := cr.GetName() + "-afs"
	desired := &core.ConfigMap{ObjectMeta: metav1.ObjectMeta{Name: n, Namespace: s.Namespace, Labels: s.Labels(), OwnerReferences: []metav1.OwnerReference{*metav1.NewControllerRef(cr, cr.GroupVersionKind())}}, Data: map[string]string{"fuse-server.toml": fmt.Sprintf("[server]\nlisten = %s\ncontroller_addr = %s\n", strconv.Quote(fmt.Sprintf("0.0.0.0:%d", s.AFS.Port)), strconv.Quote(s.AFS.ControllerAddress))}}
	current, e := r.API.CoreV1().ConfigMaps(s.Namespace).Get(ctx, n, metav1.GetOptions{})
	if apierrors.IsNotFound(e) {
		_, e = r.API.CoreV1().ConfigMaps(s.Namespace).Create(ctx, desired, metav1.CreateOptions{})
		return e
	}
	if e != nil {
		return e
	}
	if !owned(current, cr, s) {
		return contract.ErrConflict
	}
	if reflect.DeepEqual(current.Data, desired.Data) {
		return nil
	}
	current.Data = desired.Data
	_, e = r.API.CoreV1().ConfigMaps(s.Namespace).Update(ctx, current, metav1.UpdateOptions{})
	return e
}
func addAFSPod(pod *core.PodSpec, s contract.Spec) {
	yes := true
	bidirectional, receive := core.MountPropagationBidirectional, core.MountPropagationHostToContainer
	charDevice := core.HostPathCharDev
	pod.Containers[0].VolumeMounts = append(pod.Containers[0].VolumeMounts, core.VolumeMount{Name: "afs-mounts", MountPath: "/mnt/afs", MountPropagation: &receive})
	pod.Containers = append(pod.Containers, core.Container{Name: "afs-fuse", Image: s.AFS.Image, Env: []core.EnvVar{{Name: "AFS_RESOURCE_UID", ValueFrom: &core.EnvVarSource{FieldRef: &core.ObjectFieldSelector{FieldPath: "metadata.uid"}}}}, ImagePullPolicy: core.PullIfNotPresent, Command: []string{"afs-sidecar"}, Args: []string{"/etc/afs/fuse-server.toml"}, Ports: []core.ContainerPort{{Name: "afs-grpc", ContainerPort: s.AFS.Port, Protocol: core.ProtocolTCP}}, SecurityContext: &core.SecurityContext{Privileged: &yes}, Resources: core.ResourceRequirements{Requests: core.ResourceList{core.ResourceCPU: resource.MustParse("50m"), core.ResourceMemory: resource.MustParse("64Mi")}, Limits: core.ResourceList{core.ResourceCPU: resource.MustParse("500m"), core.ResourceMemory: resource.MustParse("512Mi")}}, VolumeMounts: []core.VolumeMount{{Name: "afs-mounts", MountPath: "/mnt/afs", MountPropagation: &bidirectional}, {Name: "afs-backend", MountPath: "/data/afs"}, {Name: "afs-state", MountPath: "/var/lib/media-afs"}, {Name: "afs-config", MountPath: "/etc/afs", ReadOnly: true}, {Name: "afs-device", MountPath: "/dev/fuse"}}})
	pod.Volumes = append(pod.Volumes, core.Volume{Name: "afs-mounts", VolumeSource: core.VolumeSource{EmptyDir: &core.EmptyDirVolumeSource{}}}, core.Volume{Name: "afs-state", VolumeSource: core.VolumeSource{EmptyDir: &core.EmptyDirVolumeSource{}}}, core.Volume{Name: "afs-backend", VolumeSource: core.VolumeSource{PersistentVolumeClaim: &core.PersistentVolumeClaimVolumeSource{ClaimName: s.AFS.StorageClaim}}}, core.Volume{Name: "afs-config", VolumeSource: core.VolumeSource{ConfigMap: &core.ConfigMapVolumeSource{LocalObjectReference: core.LocalObjectReference{Name: contract.Name(s.EnvironmentID, s.WorkspaceID) + "-afs"}}}}, core.Volume{Name: "afs-device", VolumeSource: core.VolumeSource{HostPath: &core.HostPathVolumeSource{Path: "/dev/fuse", Type: &charDevice}}})
}
