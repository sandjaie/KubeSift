/*
Purpose: Separate local snapshots from the bounded provider view.
Used by: KubeSift read-only investigations.
Responsibilities: Project only explicit identity fields, standardized codes and counts.
Important: Keep private data local and use explicit targets.
*/
package investigation

import (
	"encoding/json"
	"github.com/sandjaie/KubeSift/internal/kube"
	"strings"
	"time"
)

type item map[string]any
type Result struct {
	Kind    string    `json:"kind,omitempty"`
	ID      string    `json:"evidence,omitempty"`
	Source  string    `json:"source,omitempty"`
	At      time.Time `json:"at,omitzero"`
	Items   []item    `json:"items"`
	Partial bool      `json:"partial,omitempty"`
	Next    string    `json:"next,omitempty"`
	Gap     string    `json:"gap,omitempty"`
}
type Snapshot struct {
	Target     string
	Local      string `json:"-"`
	events     []localEvent
	eventBytes int
	Result     Result
}

func Project(s Snapshot) ([]byte, error) {
	b, e := json.Marshal(s.Result)
	if e != nil || len(b) > 8192 {
		return nil, ErrInvalid
	}
	return b, nil
}
func (s *Snapshot) add(i item) bool {
	n := len(s.Result.Items)
	s.Result.Items = append(s.Result.Items, i)
	if _, e := Project(*s); e != nil || n >= 50 {
		s.Result.Items = s.Result.Items[:n]
		s.Result.Partial = true
		s.Result.Gap = "truncated"
		return false
	}
	return true
}
func code(v string) string {
	const allowed = " Admitted New Cancelled BuildPodFailed BuildPodDeleted BuildPodEvicted Installing InstallReady Replacing Installed Serving Active Bound Lost Released Pending Running Succeeded Failed Unknown Ready Available Progressing ReplicaFailure Initialized Scheduled PodScheduled ContainersReady PodReadyToStartContainers DisruptionTarget Terminating Completed Complete Normal Warning True False ImagePullBackOff ErrImagePull BackOff CrashLoopBackOff Error OOMKilled Evicted ContainerCreating PodInitializing CreateContainerConfigError CreateContainerError RunContainerError InvalidImageName FailedScheduling FailedMount FailedCreate FailedAttachVolume Unhealthy Killing Started Created Pulling Pulled SuccessfulCreate SuccessfulDelete ScalingReplicaSet NewReplicaSetAvailable MinimumReplicasAvailable MinimumReplicasUnavailable ProgressDeadlineExceeded ReplicaSetUpdated ContainersNotReady Unschedulable MemoryPressure DiskPressure PIDPressure NetworkUnavailable OutOfDisk ReadyForWork deployed failed pending-install pending-upgrade superseded uninstalled uninstalling pending-rollback unknown "
	if v != "" && !strings.ContainsAny(v, " \t\r\n") && strings.Contains(allowed, " "+v+" ") {
		return v
	}
	return ""
}
func (i item) status(k, v string) {
	if x := code(v); x != "" {
		i[k] = x
	}
}
func (i item) count(k string, n *int32) {
	if n != nil {
		i[k] = *n
	}
}
func eventItem(e kube.ResourceEvent) item {
	i := item{}
	i.status("type", e.Type)
	i.status("reason", e.Reason)
	i.count("count", e.Count)
	if e.LastAt != nil {
		i["last"] = e.LastAt
	}
	return i
}
func (a *Run) entry(p kube.ResourceRef, plural string, created *time.Time, i item) (item, error) {
	if p.Connection != a.Scope.Connection || !objectNameOK(p.APIVersion, p.Kind, p.Name) || len(p.UID) > 256 || p.UID == "" {
		return nil, ErrInvalid
	}
	for _, old := range a.objects {
		q := old.ref
		if q.Name == p.Name && q.Namespace == p.Namespace && q.Kind == p.Kind && q.APIVersion == p.APIVersion && q.UID != "" && q.UID != p.UID {
			return nil, ErrStale
		}
	}
	if i == nil {
		i = item{}
	}
	a.observePod(p)
	i["ref"] = a.resource(p, plural)
	i["kind"] = p.Kind
	i["name"] = p.Name
	if created != nil {
		i["created"] = created
	}
	return i, nil
}
