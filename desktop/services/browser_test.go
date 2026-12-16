package services

import "testing"

func TestValidateExternalURL(t *testing.T) {
	ok, err := ValidateExternalURL(" https://example.com/docs ")
	if err != nil || ok != "https://example.com/docs" {
		t.Fatalf("valid URL = %q, %v", ok, err)
	}
	for _, bad := range []string{"", "file:///etc/passwd", "javascript:alert(1)", "https://"} {
		if _, err := ValidateExternalURL(bad); err == nil {
			t.Errorf("ValidateExternalURL(%q) succeeded, want error", bad)
		}
	}
}
