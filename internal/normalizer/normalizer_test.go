package normalizer

import (
	"testing"
)

func TestNormalize(t *testing.T) {
	tests := []struct {
		name    string
		input   string
		want    string
		wantErr bool
	}{
		{
			name:  "lowercase scheme",
			input: "HTTP://Example.com/path",
			want:  "http://example.com/path",
		},
		{
			name:  "lowercase host",
			input: "https://EXAMPLE.COM/path",
			want:  "https://example.com/path",
		},
		{
			name:  "remove default http port",
			input: "http://example.com:80/path",
			want:  "http://example.com/path",
		},
		{
			name:  "remove default https port",
			input: "https://example.com:443/path",
			want:  "https://example.com/path",
		},
		{
			name:  "preserve non-default port",
			input: "http://example.com:8080/path",
			want:  "http://example.com:8080/path",
		},
		{
			name:  "resolve dot-dot segments",
			input: "https://example.com/a/b/../c",
			want:  "https://example.com/a/c",
		},
		{
			name:  "strip fragment",
			input: "https://example.com/page#section",
			want:  "https://example.com/page",
		},
		{
			name:  "preserve query string",
			input: "https://example.com/search?q=go&lang=en",
			want:  "https://example.com/search?q=go&lang=en",
		},
		{
			name:  "root path",
			input: "https://example.com",
			want:  "https://example.com",
		},
		{
			name:    "reject ftp scheme",
			input:   "ftp://example.com/file",
			wantErr: true,
		},
		{
			name:    "reject javascript scheme",
			input:   "javascript:void(0)",
			wantErr: true,
		},
		{
			name:    "reject mailto",
			input:   "mailto:user@example.com",
			wantErr: true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := Normalize(tc.input)
			if tc.wantErr {
				if err == nil {
					t.Errorf("expected error for %q, got nil", tc.input)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got != tc.want {
				t.Errorf("Normalize(%q) = %q; want %q", tc.input, got, tc.want)
			}
		})
	}
}
