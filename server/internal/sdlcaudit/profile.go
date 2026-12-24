// Package sdlcaudit is the deterministic half of the SDLC-Audit squad. It reads a project's
// dossier and code, checks evidence, scores and fills report forms. It never calls a model
// (docs/specs/sdlc-audit/spec.md).
package sdlcaudit

import (
	"bytes"
	"cmp"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strings"

	"gopkg.in/yaml.v3"
)

// Profile is audit-profile.yaml. Every field is optional.
type Profile struct {
	Version       int               `yaml:"version" json:"version,omitempty"`
	Product       Product           `yaml:"product" json:"product"`
	Scope         map[string]string `yaml:"scope" json:"scope,omitempty"`
	Source        SourceSpec        `yaml:"source" json:"source"`
	Documents     DocumentSpec      `yaml:"documents" json:"documents"`
	Criteria      CriteriaSpec      `yaml:"criteria" json:"criteria"`
	DataPolicy    DataPolicy        `yaml:"data_policy" json:"data_policy"`
	Environment   Environment       `yaml:"environment" json:"environment"`
	Load          LoadSpec          `yaml:"load" json:"load"`
	History       HistorySpec       `yaml:"history" json:"history"`
	Notify        NotifySpec        `yaml:"notify" json:"notify"`
	RequirementID string            `yaml:"requirement_id_pattern" json:"requirement_id_pattern,omitempty"`
}

type Product struct {
	Name   string `yaml:"name" json:"name,omitempty"`
	Code   string `yaml:"code" json:"code,omitempty"`
	System string `yaml:"system" json:"system,omitempty"`
	Site   string `yaml:"site" json:"site,omitempty"` // "", "test" or "production"
}

type SourceSpec struct {
	Repo        string `yaml:"repo" json:"repo,omitempty"`
	BaselineRef string `yaml:"baseline_ref" json:"baseline_ref,omitempty"`
	TargetRef   string `yaml:"target_ref" json:"target_ref,omitempty"`
}

type DocumentSpec struct {
	Path         string `yaml:"path" json:"path,omitempty"`
	BaselinePath string `yaml:"baseline_path" json:"baseline_path,omitempty"`
	EvidencePath string `yaml:"evidence_path" json:"evidence_path,omitempty"`
}

type CriteriaSpec struct {
	Path string `yaml:"path" json:"path,omitempty"`
	Pack string `yaml:"pack" json:"pack,omitempty"`
}

func (c CriteriaSpec) pack() string { return cmp.Or(c.Pack, DefaultPack) }

// DefaultPack is the name of the form pack when the profile gives none.
const DefaultPack = "default"

type DataPolicy struct {
	ExternalModels string `yaml:"external_models" json:"external_models,omitempty"` // "", "allowed" or "denied"
}

type Environment struct {
	BaseURL      string   `yaml:"base_url" json:"base_url,omitempty"`
	AllowedHosts []string `yaml:"allowed_hosts" json:"allowed_hosts,omitempty"`
	Login        Login    `yaml:"login" json:"login"`
	TestData     string   `yaml:"test_data" json:"test_data,omitempty"`
	Disposable   bool     `yaml:"disposable" json:"disposable,omitempty"`
	Network      string   `yaml:"network" json:"network,omitempty"`
	Servers      []Server `yaml:"servers" json:"servers,omitempty"`
}

// Server describes a machine of the test environment, for the report only.
type Server struct {
	Name     string `yaml:"name" json:"name"`
	Count    int    `yaml:"count" json:"count,omitempty"`
	CPU      string `yaml:"cpu" json:"cpu,omitempty"`
	RAM      string `yaml:"ram" json:"ram,omitempty"`
	Software string `yaml:"software" json:"software,omitempty"`
}

// Login names environment variables. The values never appear in a profile.
type Login struct {
	UserEnv     string `yaml:"user_env" json:"user_env,omitempty"`
	PasswordEnv string `yaml:"password_env" json:"password_env,omitempty"`
}

type LoadSpec struct {
	AuthorizationIssue string `yaml:"authorization_issue" json:"authorization_issue,omitempty"`
	BaselineResults    string `yaml:"baseline_results" json:"baseline_results,omitempty"`
	MaxTotalMinutes    int    `yaml:"max_total_minutes" json:"max_total_minutes,omitempty"`
}

type HistorySpec struct {
	PreviousRun string `yaml:"previous_run" json:"previous_run,omitempty"`
	PriorIssues string `yaml:"prior_issues" json:"prior_issues,omitempty"`
}

type NotifySpec struct {
	TelegramChatEnv string `yaml:"telegram_chat_env" json:"telegram_chat_env,omitempty"`
}

var secretKey = regexp.MustCompile(`(?mi)^\s*["']?(password|passwd|token|secret|api_key)["']?\s*:|[{,]\s*["']?(password|passwd|token|secret|api_key)["']?\s*:`)

// ParseProfile reads audit-profile.yaml and refuses unknown keys, so a misspelt key is
// an error and not a silently applied default.
func ParseProfile(raw []byte) (Profile, error) {
	var p Profile
	if m := secretKey.Find(raw); m != nil {
		return p, fmt.Errorf("the profile holds a secret in the clear (%s): name the environment variable instead, for example password_env", strings.Trim(strings.TrimSpace(string(m)), "{,: "))
	}
	if err := decodeStrict(raw, &p); err != nil {
		return p, fmt.Errorf("audit profile: %w", err)
	}
	if s := p.Product.Site; s != "" && s != "test" && s != "production" {
		return p, fmt.Errorf("audit profile: product.site is %q; use test or production", s)
	}
	if m := p.DataPolicy.ExternalModels; m != "" && m != "allowed" && m != "denied" {
		return p, fmt.Errorf("audit profile: data_policy.external_models is %q; use allowed or denied", m)
	}
	if p.RequirementID != "" {
		if _, err := regexp.Compile(p.RequirementID); err != nil {
			return p, fmt.Errorf("audit profile: requirement_id_pattern: %w", err)
		}
	}
	return p, nil
}

// ParseYAML reads a file of an agent and refuses unknown keys.
func ParseYAML(raw []byte, into any) error { return decodeStrict(raw, into) }

func decodeStrict(raw []byte, into any) error {
	dec := yaml.NewDecoder(bytes.NewReader(raw))
	dec.KnownFields(true)
	if err := dec.Decode(into); err != nil && !errors.Is(err, io.EOF) {
		return err
	}
	return nil
}
