package services

import (
	"errors"
	"net/url"
	"strings"
)

// ValidateExternalURL accepts only absolute http(s) URLs for opening in the
// system browser.
func ValidateExternalURL(raw string) (string, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return "", err
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return "", errors.New("only http and https URLs are allowed")
	}
	if u.Host == "" {
		return "", errors.New("URL host is required")
	}
	return u.String(), nil
}
