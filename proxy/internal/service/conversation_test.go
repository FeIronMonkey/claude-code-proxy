package service

import "testing"

func TestValidateSessionID(t *testing.T) {
	tests := []struct {
		id    string
		valid bool
	}{
		{"abc123", true},
		{"", false},
		{"../etc/passwd", false},
		{"foo/bar", false},
		{"..", false},
	}

	for _, tt := range tests {
		err := ValidateSessionID(tt.id)
		if (err == nil) != tt.valid {
			t.Errorf("ValidateSessionID(%q) valid=%v, err=%v", tt.id, tt.valid, err)
		}
	}
}

func TestValidateProjectPath(t *testing.T) {
	tests := []struct {
		path  string
		valid bool
	}{
		{"-Users-me-dev-project", true},
		{"", false},
		{"../secret", false},
		{"foo/../../../etc", false},
	}

	for _, tt := range tests {
		_, err := ValidateProjectPath(tt.path)
		if (err == nil) != tt.valid {
			t.Errorf("ValidateProjectPath(%q) valid=%v, err=%v", tt.path, tt.valid, err)
		}
	}
}
