/*
Purpose: Read a status previously displayed in the Helm workspace.
Used by: KubeSift read-only investigations.
Responsibilities: Return only the captured release summary in the same live snapshot.
Important: Keep private data local and use explicit targets.
*/
package helmreader

import "time"

type CapturedRelease struct {
	Name, Revision, Status string
	At                     time.Time
}

func (s *Service) CapturedStatus(q Scope) (CapturedRelease, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	snap := s.snapshots[scopeKey{q.Connection, q.Namespace, q.Driver}]
	if snap == nil || q.ReleaseName == "" || validateScope(q) != nil {
		return CapturedRelease{}, false
	}
	v, ok := snap.captured[q.ReleaseName]
	return v, ok
}
