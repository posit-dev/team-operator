package core

import (
	"net/url"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestAlignSpecDBHost(t *testing.T) {
	tests := []struct {
		name     string
		spec     string
		main     string
		match    bool
		wantHost string
	}{
		{"no ports", "postgres://u@db.example.com/app", "postgres://admin@db.example.com/main", true, "db.example.com"},
		{"main has port, spec has none", "postgres://u@db.example.com/app", "postgres://admin@db.example.com:5433/main", true, "db.example.com:5433"},
		{"same explicit port", "postgres://u@db.example.com:5433/app", "postgres://admin@db.example.com:5433/main", true, "db.example.com:5433"},
		{"different explicit ports", "postgres://u@db.example.com:5434/app", "postgres://admin@db.example.com:5433/main", false, "db.example.com:5434"},
		{"spec has port, main has none", "postgres://u@db.example.com:5433/app", "postgres://admin@db.example.com/main", false, "db.example.com:5433"},
		{"different hosts", "postgres://u@other.example.com/app", "postgres://admin@db.example.com:5433/main", false, "other.example.com"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			spec, err := url.Parse(tt.spec)
			require.NoError(t, err)
			main, err := url.Parse(tt.main)
			require.NoError(t, err)
			assert.Equal(t, tt.match, alignSpecDBHost(spec, main))
			assert.Equal(t, tt.wantHost, spec.Host)
		})
	}
}
