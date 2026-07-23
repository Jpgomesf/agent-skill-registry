package skillpack

import "testing"

func TestValidationErrorError(t *testing.T) {
	err := &ValidationError{Errors: []FieldError{
		{Field: "name", Reason: ReasonBadFrontmatter},
		{Field: "archive", Reason: ReasonTooLarge},
	}}
	got := err.Error()
	want := "validation failed: name: bad_frontmatter; archive: too_large"
	if got != want {
		t.Fatalf("Error() = %q, want %q", got, want)
	}
}

func TestReasonTokensAreStable(t *testing.T) {
	cases := map[string]string{
		ReasonPathTraversal:  "path_traversal",
		ReasonTooLarge:       "too_large",
		ReasonTooManyFiles:   "too_many_files",
		ReasonMissingSkillMD: "missing_skill_md",
		ReasonBadFrontmatter: "bad_frontmatter",
		ReasonNotGzip:        "not_gzip",
		ReasonSymlink:        "symlink",
	}
	for got, want := range cases {
		if got != want {
			t.Errorf("reason token = %q, want %q", got, want)
		}
	}
}
