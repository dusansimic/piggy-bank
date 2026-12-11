package config_test

import (
	"testing"

	"github.com/dusansimic/piggy-bank/backend/internal/config"
)

func TestAPIPort(t *testing.T) {
	tests := []struct {
		name    string
		env     string
		want    int
		wantErr bool
	}{
		{name: "empty uses default", env: "", want: config.DefaultAPIPort},
		{name: "valid", env: "18080", want: 18080},
		{name: "not a number", env: "abc", wantErr: true},
		{name: "zero", env: "0", wantErr: true},
		{name: "too large", env: "70000", wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("API_PORT", tt.env)
			got, err := config.APIPort()
			if (err != nil) != tt.wantErr {
				t.Fatalf("APIPort() error = %v, wantErr %v", err, tt.wantErr)
			}
			if got != tt.want {
				t.Fatalf("APIPort() = %d, want %d", got, tt.want)
			}
		})
	}
}
