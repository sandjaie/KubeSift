/*
Purpose: Normalize local provider profiles.
Used by: The native AI configuration service.
Responsibilities: Bound user inputs and maintain unique display names.
Important: Only native input types can accept credentials.
*/
package ai

import (
	"errors"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

var invalid = errors.New("Invalid provider configuration.")
var stale = errors.New("Settings or sources changed. Refresh and review again.")

type Provider string
type Auth string
type Endpoint struct {
	Provider Provider `json:"provider"`
	BaseURL  string   `json:"baseURL"`
	Auth     Auth     `json:"auth"`
}
type Profile struct {
	ID       string   `json:"id"`
	Revision string   `json:"revision"`
	Name     string   `json:"name"`
	Endpoint Endpoint `json:"endpoint"`
	Model    string   `json:"model"`
}
type Config struct {
	Revision    string       `json:"revision"`
	DefaultID   string       `json:"defaultID"`
	Profiles    []Profile    `json:"profiles"`
	Assignments []Assignment `json:"assignments"`
	Warnings    []string     `json:"warnings"`
}

func textOK(s string, n int) bool {
	return s != "" && utf8.ValidString(s) && utf8.RuneCountInString(s) <= n && strings.IndexFunc(s, unicode.IsControl) < 0
}
func modelOK(s string) bool { return textOK(s, 256) && strings.IndexFunc(s, unicode.IsSpace) < 0 }
func validKey(s string) bool {
	return len(s) > 0 && len(s) <= 8192 && strings.IndexFunc(s, func(r rune) bool { return r < 33 || r > 126 }) < 0
}
func NormalizeProfile(p Profile, list []Profile) (Profile, error) {
	if (p.ID == "" && len(list) >= 32) || !modelOK(p.Model) {
		return Profile{}, invalid
	}
	ep, e := canonical(p.Endpoint)
	if e != nil {
		return Profile{}, e
	}
	p.Endpoint = ep
	used := func(s string) bool {
		for _, v := range list {
			if (p.ID == "" || p.ID != v.ID) && strings.EqualFold(v.Name, s) {
				return true
			}
		}
		return false
	}
	if p.Name == "" {
		base := providers[ep.Provider].name
		p.Name = base
		for n := 2; used(p.Name); n++ {
			p.Name = base + " " + strconv.Itoa(n)
		}
	} else {
		if !textOK(p.Name, 80) {
			return Profile{}, invalid
		}
		p.Name = strings.TrimSpace(p.Name)
		if p.Name == "" || used(p.Name) {
			return Profile{}, errors.New("Enter a unique profile name.")
		}
	}
	return p, nil
}
func (c Config) index(id string) int {
	for i, p := range c.Profiles {
		if p.ID == id {
			return i
		}
	}
	return -1
}
