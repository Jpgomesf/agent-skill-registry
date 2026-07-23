// Package skillpack provides pure (zero-I/O) validation of skill-pack
// tarballs and their SKILL.md YAML frontmatter. It has no dependency on any
// other internal package.
package skillpack

import "strings"

// Manifest is the parsed SKILL.md frontmatter. json tags feed the versions
// manifest jsonb column; yaml tags drive frontmatter unmarshaling.
type Manifest struct {
	Name        string   `json:"name"                yaml:"name"`
	Description string   `json:"description"         yaml:"description"`
	Version     string   `json:"version,omitempty"   yaml:"version"`
	License     string   `json:"license,omitempty"   yaml:"license"`
	Keywords    []string `json:"keywords,omitempty"  yaml:"keywords"`
}

// ValidateResult carries the manifest, the sorted regular-file list, and
// non-fatal forward-compat warnings (unknown frontmatter keys, etc.).
type ValidateResult struct {
	Manifest Manifest
	Files    []string
	Warnings []string
}

// Limits carries the size/count caps applied during validation. The caller
// (registry) builds these from config; skillpack never reads config itself.
type Limits struct {
	MaxUncompressedBytes int64
	MaxTarballFiles      int
}

// FieldError is a single per-field validation failure. Reason is one of the
// stable metric reason tokens below.
type FieldError struct {
	Field  string `json:"field"`
	Reason string `json:"reason"`
}

// ValidationError aggregates per-field failures for problem+json errors[].
type ValidationError struct {
	Errors []FieldError
}

func (e *ValidationError) Error() string {
	parts := make([]string, len(e.Errors))
	for i, fe := range e.Errors {
		parts[i] = fe.Field + ": " + fe.Reason
	}
	return "validation failed: " + strings.Join(parts, "; ")
}

// Reason tokens — MUST match the registry_validation_failures_total{reason}
// label set (contracts §5.1). Do not add values outside that bounded set.
const (
	ReasonPathTraversal  = "path_traversal"
	ReasonTooLarge       = "too_large"
	ReasonTooManyFiles   = "too_many_files"
	ReasonMissingSkillMD = "missing_skill_md"
	ReasonBadFrontmatter = "bad_frontmatter"
	ReasonNotGzip        = "not_gzip"
	ReasonSymlink        = "symlink"
)
