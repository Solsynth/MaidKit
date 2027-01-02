package app

import "testing"

func TestWebServerSiteURL(t *testing.T) {
	cases := []struct {
		name string
		site webServerSite
		host string
		url  string
	}{
		{"https bare host", webServerSite{ServerNames: []string{"example.com"}, HTTPS: true}, "example.com", "https://example.com"},
		{"http explicit", webServerSite{ServerNames: []string{"example.com"}, HTTPS: false}, "example.com", "http://example.com"},
		{"scheme prefix stripped", webServerSite{ServerNames: []string{"https://example.com/path"}, HTTPS: true}, "example.com/path", "https://example.com/path"},
		{"comma split", webServerSite{ServerNames: []string{"example.com,www.example.com"}, HTTPS: true}, "example.com", "https://example.com"},
		{"port host", webServerSite{ServerNames: []string{"example.com:8443"}, HTTPS: true}, "example.com:8443", "https://example.com:8443"},
		{"listen only skipped", webServerSite{Listen: []string{"80"}, ServerNames: []string{":80"}}, "", ""},
		{"placeholder skipped", webServerSite{ServerNames: []string{"{host}"}}, "", ""},
		{"wildcard not host", webServerSite{ServerNames: []string{"*.example.com"}, HTTPS: true}, "*.example.com", "https://*.example.com"},
		{"no hostname", webServerSite{Name: "nginx.conf"}, "", ""},
	}
	for _, tc := range cases {
		if got := tc.site.primaryHost(); got != tc.host {
			t.Errorf("%s: primaryHost = %q, want %q", tc.name, got, tc.host)
		}
		if got := tc.site.siteURL(); got != tc.url {
			t.Errorf("%s: siteURL = %q, want %q", tc.name, got, tc.url)
		}
	}
}
