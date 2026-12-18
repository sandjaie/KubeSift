/*
Purpose: Coordinate confirmed workload operations across action types.
Used by: Native reviewed resource operations.
Responsibilities: Bind tokens, share target locks and retain bounded session results.
Important: Wrong-action tokens are never consumed or revealed.
*/
package operation

import (
	"context"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/sandjaie/KubeSift/internal/connection"
	"github.com/sandjaie/KubeSift/internal/kube"
	"github.com/sandjaie/KubeSift/internal/model"
)

const reviewTTL = 5 * time.Minute
const operationDeadline = 30 * time.Second

type OperationResult struct {
	InstalledCSV  *kube.ResourceRef   `json:"installedCSV,omitempty"`
	ReturnedBuild *kube.ResourceRef   `json:"returnedBuild,omitempty"`
	Node          *NodeProgress       `json:"node,omitempty"`
	Action        string              `json:"action"`
	Cluster       string              `json:"cluster"`
	OperationID   string              `json:"operationID"`
	Resource      kube.ResourceRef    `json:"resource"`
	StartedAt     time.Time           `json:"startedAt"`
	FinishedAt    *time.Time          `json:"finishedAt"`
	State         string              `json:"state"`
	Problem       *model.Problem      `json:"problem"`
	Scale         *ScaleResultData    `json:"scale"`
	Restart       *RestartResultData  `json:"restart"`
	Delete        *DeleteResultData   `json:"delete"`
	Rollback      *RollbackResultData `json:"rollback,omitempty"`
	Edit          *kube.EditTarget    `json:"edit,omitempty"`
	Create        *CreateResultData   `json:"create,omitempty"`
	Apply         *ApplyResultData    `json:"apply,omitempty"`
}

// operationKey shares locks across API versions of the same canonical resource.
func operationKey(result OperationResult) kube.ResourceRef {
	key := result.Resource
	key.UID = ""
	if result.Create != nil {
		key.APIVersion, key.Kind = result.Create.Target.Group, result.Create.Target.Resource
	} else if result.Apply != nil {
		key.APIVersion, key.Kind = result.Apply.Target.Group, result.Apply.Target.Resource
	} else if result.Edit != nil {
		key.APIVersion, key.Kind = result.Edit.Group, result.Edit.Resource
	} else if operatorAction(result.Action) {
		key.APIVersion = "operators.coreos.com"
		key.Kind = map[string]string{"Subscription": "subscriptions", "InstallPlan": "installplans", "ClusterServiceVersion": "clusterserviceversions"}[key.Kind]
	} else if buildAction(result.Action) {
		key.APIVersion, key.Kind = "build.openshift.io", "builds"
		if result.Resource.Kind == "BuildConfig" {
			key.Kind = "buildconfigs"
		}
	} else if routeAction(result.Action) {
		key.APIVersion, key.Kind = "route.openshift.io", "routes"
	} else if result.Node != nil {
		key.APIVersion, key.Kind = "", "nodes"
	} else if _, plural := deleteTarget(result.Resource); plural != "" {
		group, _, grouped := strings.Cut(key.APIVersion, "/")
		if !grouped {
			group = ""
		}
		key.APIVersion, key.Kind = group, plural
	}
	if key.Namespace == "" && ((key.APIVersion == kube.ProjectGroup && (key.Kind == "projects" || key.Kind == "projectrequests")) || (key.APIVersion == kube.ProjectVersion && key.Kind == "Project")) {
		key.APIVersion, key.Kind = "", "namespaces"
	}
	return key
}

type CreateResultData struct {
	Target          kube.ManifestAddress `json:"target"`
	ResourceVersion string               `json:"resourceVersion"`
}

type ScaleResultData struct {
	Before    int32  `json:"before"`
	Requested int32  `json:"requested"`
	Reported  *int32 `json:"reported"`
}

type RestartResultData struct {
	RequestedAt     string `json:"requestedAt"`
	ResponseDiffers bool   `json:"responseDiffers"`
}

type pendingReview struct {
	result          OperationResult
	expires         time.Time
	acknowledgement string
	payload         any
	draftID         string
	revision        uint64
}

type operationRecord struct {
	ctx    context.Context
	cancel context.CancelFunc
	token  string
	result OperationResult
}

type Coordinator struct {
	nodeWorkers sync.WaitGroup
	mu          sync.Mutex
	connections *connection.Manager
	now         func() time.Time
	ctx         context.Context
	stop        context.CancelFunc
	prepares    chan struct{}
	pending     map[string]pendingReview
	captures    map[string]operationDraft
	results     map[string]*operationRecord
	byToken     map[string]string
	active      map[kube.ResourceRef]bool
	order       []string
	expiry      *time.Timer
}

func NewCoordinator(connections *connection.Manager, now func() time.Time) *Coordinator {
	if now == nil {
		now = time.Now
	}
	ctx, stop := context.WithCancel(context.Background())
	c := &Coordinator{connections: connections, now: now, ctx: ctx, stop: stop, prepares: make(chan struct{}, 16),
		pending: map[string]pendingReview{}, captures: map[string]operationDraft{}, results: map[string]*operationRecord{}, byToken: map[string]string{}, active: map[kube.ResourceRef]bool{}}
	if connections != nil {
		connections.AddCleanup(c.CloseConnection)
	}
	return c
}

func (s *Coordinator) prepare(ctx context.Context) (context.Context, func(), error) {
	select {
	case s.prepares <- struct{}{}:
	default:
		return nil, nil, model.Fail("busy", "Too many operation preparations")
	}
	ctx, cancel := context.WithTimeout(ctx, operationDeadline)
	stop := context.AfterFunc(s.ctx, cancel)
	release := func() { stop(); cancel(); <-s.prepares }
	if ctx.Err() != nil || s.ctx.Err() != nil {
		release()
		return nil, nil, model.Fail("cancelled", "Operation review cancelled")
	}
	return ctx, release, nil
}

func (s *Coordinator) save(ctx context.Context, review pendingReview) (string, time.Time, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if ctx.Err() != nil || s.ctx.Err() != nil {
		return "", time.Time{}, model.Fail("cancelled", "Operation review cancelled")
	}
	if s.connections != nil {
		if err := s.connections.Validate(review.result.Resource.Connection); err != nil {
			return "", time.Time{}, err
		}
	}
	now := s.now()
	s.prune(now)
	if review.draftID != "" {
		if draft, ok := s.captures[review.draftID]; !ok || draft.action != review.result.Action || draft.revision != review.revision {
			return "", time.Time{}, model.Fail("expired", "The editor capture changed or expired")
		}
	}
	if len(s.pending)+len(s.captures) >= 128 {
		return "", time.Time{}, model.Fail("busy", "Too many pending operation reviews")
	}
	token := model.ID()
	review.expires = now.Add(reviewTTL)
	if review.draftID != "" {
		draft := s.captures[review.draftID]
		draft.expires = review.expires
		s.captures[review.draftID] = draft
	}
	s.pending[token] = review
	s.scheduleExpiry(now)
	return token, review.expires, nil
}

func (s *Coordinator) begin(action, token, acknowledgement string) (*pendingReview, OperationResult, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	review, ok := s.pending[token]
	if ok && review.result.Action == action {
		delete(s.pending, token)
	} else {
		ok = false
	}
	s.prune(now)
	if record := s.results[s.byToken[token]]; record != nil && record.result.Action == action {
		return nil, copyOperationResult(record.result), nil
	}
	var err error
	switch {
	case !ok:
		err = model.Fail("invalid_token", "Operation review is unavailable. Prepare a new review.")
	case !now.Before(review.expires):
		err = model.Fail("expired", "Operation review expired. Prepare a new review.")
	case review.acknowledgement != "" && review.acknowledgement != acknowledgement:
		err = model.Fail("acknowledgement", "The workload name did not match. Prepare a new review.")
	case s.ctx.Err() != nil:
		err = model.Fail("cancelled", "Operation service is closed")
	case review.result.Node != nil && review.result.Node.Action == "drain" && s.drainLimit(review.result.Resource.Connection):
		err = model.Fail("busy", "A drain is already active on this connection or two drains are running")
	case len(s.active) >= 4 || s.active[operationKey(review.result)]:
		err = model.Fail("busy", "An operation is already in progress or the execution limit was reached")
	}
	if err != nil {
		return nil, OperationResult{}, err
	}
	if review.draftID != "" {
		if action == "create" || action == "apply" {
			s.revokeDraft(review.draftID)
		} else {
			s.dropDraft(review.draftID)
		}
	}
	result := review.result
	result.OperationID, result.StartedAt, result.State = model.ID(), now, "executing"
	s.active[operationKey(result)] = true
	s.byToken[token] = result.OperationID
	record := &operationRecord{token: token, result: copyOperationResult(result)}
	if result.Node != nil {
		p := review.payload.(NodePreview)
		record.ctx, record.cancel = context.WithTimeout(s.ctx, time.Duration(p.WaitPreset)*time.Minute)
		s.nodeWorkers.Add(1)
	}
	s.results[result.OperationID] = record
	s.order = append(s.order, result.OperationID)
	return &review, result, nil
}

func (s *Coordinator) finish(result OperationResult) OperationResult {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	result.FinishedAt = &now
	s.results[result.OperationID].result = result
	delete(s.active, operationKey(result))
	s.prune(now)
	s.scheduleExpiry(now)
	return copyOperationResult(result)
}

func (s *Coordinator) revoke(action, token string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.pending[token].result.Action == action {
		delete(s.pending, token)
	}
}

func copyOperationResult(result OperationResult) OperationResult {
	if result.Node != nil {
		v := *result.Node
		v.Rows = slices.Clone(v.Rows)
		v.Counts = maps.Clone(v.Counts)
		if v.Cordoned != nil {
			x := *v.Cordoned
			v.Cordoned = &x
		}
		result.Node = &v
	}
	if result.Problem != nil {
		value := *result.Problem
		result.Problem = &value
	}
	if result.FinishedAt != nil {
		value := *result.FinishedAt
		result.FinishedAt = &value
	}
	if result.Scale != nil {
		value := *result.Scale
		if value.Reported != nil {
			reported := *value.Reported
			value.Reported = &reported
		}
		result.Scale = &value
	}
	if result.Restart != nil {
		value := *result.Restart
		result.Restart = &value
	}
	if result.Delete != nil {
		value := *result.Delete
		result.Delete = &value
	}
	if result.Rollback != nil {
		value := *result.Rollback
		result.Rollback = &value
	}
	if result.Edit != nil {
		value := *result.Edit
		result.Edit = &value
	}
	if result.Create != nil {
		value := *result.Create
		result.Create = &value
	}
	if result.Apply != nil {
		value := *result.Apply
		result.Apply = &value
	}
	return result
}

func (s *Coordinator) GetOperationResult(id string) (OperationResult, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.prune(s.now())
	if record := s.results[id]; record != nil {
		return copyOperationResult(record.result), nil
	}
	return OperationResult{}, model.Fail("not_found", "Operation result is unavailable")
}

func (s *Coordinator) ListOperationResults() []OperationResult {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.prune(s.now())
	results := make([]OperationResult, 0, len(s.order))
	for i := len(s.order) - 1; i >= 0; i-- {
		r := s.results[s.order[i]].result
		if r.Node != nil {
			summary := *r.Node
			summary.Rows = nil
			r.Node = &summary
		}
		results = append(results, copyOperationResult(r))
	}
	return results
}

func (s *Coordinator) prune(now time.Time) {
	for id, draft := range s.captures {
		if !now.Before(draft.expires) {
			s.dropDraft(id)
		}
	}
	for token, p := range s.pending {
		if !now.Before(p.expires) {
			delete(s.pending, token)
		}
	}
	for token, id := range s.byToken {
		result := s.results[id].result
		if result.FinishedAt != nil && !now.Before(result.FinishedAt.Add(10*time.Minute)) {
			delete(s.byToken, token)
			if result.Node != nil && len(result.Node.Rows) > 0 {
				result.Node.Rows = nil
				result.Node.DetailsExpired = true
			}
		}
	}
	// Preserve active records and only drop the earliest completed operation.
	if len(s.results)-len(s.active) <= 100 {
		return
	}
	var oldest string
	for _, id := range s.order {
		result := s.results[id].result
		if result.FinishedAt != nil && (oldest == "" || result.FinishedAt.Before(*s.results[oldest].result.FinishedAt)) {
			oldest = id
		}
	}
	if oldest == "" {
		return
	}
	delete(s.byToken, s.results[oldest].token)
	delete(s.results, oldest)
	for i, id := range s.order {
		if id == oldest {
			s.order = append(s.order[:i], s.order[i+1:]...)
			break
		}
	}
}

func (s *Coordinator) scheduleExpiry(now time.Time) {
	if s.expiry != nil {
		s.expiry.Stop()
		s.expiry = nil
	}
	if s.ctx.Err() != nil {
		return
	}
	var earliest time.Time
	consider := func(expiry time.Time) {
		if earliest.IsZero() || expiry.Before(earliest) {
			earliest = expiry
		}
	}
	for _, p := range s.pending {
		consider(p.expires)
	}
	for _, capture := range s.captures {
		consider(capture.expires)
	}
	for _, id := range s.byToken {
		if finished := s.results[id].result.FinishedAt; finished != nil {
			consider(finished.Add(10 * time.Minute))
		}
	}
	if earliest.IsZero() {
		return
	}
	s.expiry = time.AfterFunc(earliest.Sub(now), func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		now := s.now()
		s.prune(now)
		s.scheduleExpiry(now)
	})
}

func (s *Coordinator) CloseConnection(ref model.ConnectionRef) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, record := range s.results {
		if record.result.Resource.Connection == ref && record.cancel != nil {
			record.cancel()
		}
	}
	for id, draft := range s.captures {
		if draft.connection == ref {
			s.dropDraft(id)
		}
	}
	for token, review := range s.pending {
		if review.result.Resource.Connection == ref {
			delete(s.pending, token)
		}
	}
}
func (s *Coordinator) Close() {
	defer s.nodeWorkers.Wait()
	s.stop()
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.expiry != nil {
		s.expiry.Stop()
		s.expiry = nil
	}
	clear(s.pending)
	clear(s.captures)
}

func (s *Coordinator) storeDraft(ctx context.Context, id string, draft operationDraft) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if ctx.Err() != nil || s.ctx.Err() != nil {
		return model.Fail("cancelled", "Opening the editor was cancelled")
	}
	if err := s.connections.Validate(draft.connection); err != nil {
		return err
	}
	now := s.now()
	s.prune(now)
	if len(s.pending)+len(s.captures) >= 128 {
		return model.Fail("busy", "Too many pending operations and editor captures")
	}
	draft.expires = now.Add(reviewTTL)
	s.captures[id] = draft
	s.scheduleExpiry(now)
	return nil
}

func (s *Coordinator) closeDraft(action, id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.captures[id].action == action {
		s.dropDraft(id)
		s.scheduleExpiry(s.now())
	}
}

func (s *Coordinator) dropDraft(id string) {
	delete(s.captures, id)
	s.revokeDraft(id)
}

func (s *Coordinator) revokeDraft(id string) {
	for token, review := range s.pending {
		if review.draftID == id {
			delete(s.pending, token)
		}
	}
}

func (s *Coordinator) reviseDraft(action, id string, sift bool) (operationDraft, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.prune(s.now())
	draft, ok := s.captures[id]
	if !ok || draft.action != action || draft.sift != sift {
		return operationDraft{}, model.Fail("expired", "The editor capture expired. Reopen the editor and review again")
	}
	draft.revision++
	next := draft
	next.applyConflict = nil
	s.captures[id] = next
	s.revokeDraft(id)
	return draft, nil
}

// SupportsWorkloadAction uses the native fixed routes before reading a
// suggested target. Strategy and permission checks still run on preparation.
func SupportsWorkloadAction(action string, ref kube.ResourceRef) bool {
	var path string
	switch action {
	case "scale":
		path, _ = scaleTarget(ref)
	case "restart", "rollback":
		path, _ = workloadTarget(ref)
	case "delete":
		if ref.Kind != "Project" {
			path, _ = deleteTarget(ref)
		}
	}
	return path != ""
}
