/*
Purpose: Resolve an explicit cluster assignment.
Used by: The native AI configuration service.
Responsibilities: Keep source identities independent from context labels.
Important: Never replace an unavailable profile with the default.
*/
package ai

type Target struct {
	SourceID   string `json:"sourceID"`
	SnapshotID string `json:"snapshotID"`
	Context    string `json:"context"`
}
type Assignment struct {
	ModelOverride string `json:"modelOverride,omitempty"`
	SourceID      string `json:"sourceID"`
	Context       string `json:"context"`
	Fingerprint   string `json:"fingerprint"`
	Mode          string `json:"mode"`
	ProfileID     string `json:"profileID"`
}
type Resolution struct {
	Status          string   `json:"status"`
	Origin          string   `json:"origin"`
	ProfileID       string   `json:"profileID"`
	ProfileRevision string   `json:"profileRevision"`
	Provider        Provider `json:"provider"`
	Model           string   `json:"model"`
	Destination     string   `json:"destination"`
	Revision        string   `json:"revision"`
}

type Identity struct {
	Target
	Fingerprint string
}

func (a Assignment) valid(c Config) bool {
	if a.ModelOverride != "" && (a.Mode != "profile" || !modelOK(a.ModelOverride) || checkText(a.ModelOverride) != nil) {
		return false
	}
	return a.SourceID != "" && a.Context != "" && a.Fingerprint != "" && ((a.Mode == "disabled" || a.Mode == "inherit") && a.ProfileID == "" || a.Mode == "profile" && a.ProfileID != "" && c.index(a.ProfileID) >= 0)
}
func Resolve(c Config, id Identity) Resolution {
	r := Resolution{Status: "unavailable", Revision: c.Revision, Origin: "inherit"}
	if id.SourceID == "" || id.Context == "" || id.SnapshotID == "" || id.Fingerprint == "" {
		return r
	}
	chosen := c.DefaultID
	for _, a := range c.Assignments {
		if a.Context != id.Context || a.SourceID != id.SourceID {
			continue
		}
		r.Origin = a.Mode
		if a.Fingerprint != id.Fingerprint {
			r.Status = "review"
			return r
		}
		if a.Mode == "disabled" {
			r.Status = "disabled"
			return r
		}
		if !a.valid(c) {
			r.Status = "invalidPin"
			return r
		}
		if a.Mode == "profile" {
			chosen = a.ProfileID
			r.Model = a.ModelOverride
		}
		break
	}
	i := c.index(chosen)
	if chosen == "" || i < 0 {
		r.Status = "noDefault"
		return r
	}
	p := c.Profiles[i]
	r.Status = "configured"
	r.Provider = p.Endpoint.Provider
	r.Destination = p.Endpoint.BaseURL
	r.ProfileID = p.ID
	r.ProfileRevision = p.Revision
	if r.Model == "" {
		r.Model = p.Model
	}
	return r
}
