package utils

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestMergeCIDRs(t *testing.T) {
	tests := []struct {
		name string
		in   []string
		want []string
	}{
		{"empty", nil, nil},
		{"single", []string{"10.0.0.0/24"}, []string{"10.0.0.0/24"}},
		{"duplicates", []string{"10.0.0.0/24", "10.0.0.0/24"}, []string{"10.0.0.0/24"}},
		{"contained", []string{"10.0.5.0/24", "10.0.0.0/16", "10.0.255.255/32"}, []string{"10.0.0.0/16"}},
		{"halves", []string{"10.0.1.0/24", "10.0.0.0/24"}, []string{"10.0.0.0/23"}},
		{"adjacent but not halves", []string{"10.0.1.0/24", "10.0.2.0/24"}, []string{"10.0.1.0/24", "10.0.2.0/24"}},
		{"gap", []string{"10.0.0.0/24", "10.0.2.0/24"}, []string{"10.0.0.0/24", "10.0.2.0/24"}},
		{"cascade", []string{"10.0.0.0/24", "10.0.1.0/24", "10.0.2.0/24", "10.0.3.0/24"}, []string{"10.0.0.0/22"}},
		{"mixed sizes", []string{"10.0.0.0/24", "10.0.1.0/25", "10.0.1.128/25"}, []string{"10.0.0.0/23"}},
		{"contained in joined range", []string{"10.0.0.0/24", "10.0.1.0/24", "10.0.1.64/26"}, []string{"10.0.0.0/23"}},
		{"host bits", []string{"10.0.0.7/24"}, []string{"10.0.0.0/24"}},
		{"numeric order", []string{"100.0.0.0/8", "20.0.0.0/8", "3.0.0.0/8"}, []string{"3.0.0.0/8", "20.0.0.0/8", "100.0.0.0/8"}},
		{"ipv4 whole space", []string{"128.0.0.0/1", "0.0.0.0/1"}, []string{"0.0.0.0/0"}},
		{"ipv6", []string{"2001:db8:0:1::/64", "2001:db8::/64", "2001:db8::1/128"}, []string{"2001:db8::/63"}},
		{"families stay apart", []string{"::/0", "0.0.0.0/0", "::ffff:1.2.3.0/120"}, []string{"0.0.0.0/0", "::/0"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			merged, err := mergeCIDRs(tt.in)
			require.NoError(t, err)
			var got []string
			for _, prefix := range merged {
				got = append(got, prefix.String())
			}
			assert.Equal(t, tt.want, got)
		})
	}
}

func TestMergeCIDRsInvalid(t *testing.T) {
	_, err := mergeCIDRs([]string{"10.0.0.0/24", "nope"})
	assert.ErrorContains(t, err, "merge range 2: ")
}
