package main

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestTermSize_Set(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		in      string
		want    termSize
		wantErr bool
	}{
		{in: "120x40", want: termSize{120, 40}},
		{in: "80x24", want: termSize{80, 24}},
		{in: "120", wantErr: true},
		{in: "10x5", wantErr: true},
		{in: "wide", wantErr: true},
	} {
		t.Run(tc.in, func(t *testing.T) {
			t.Parallel()
			var got termSize
			err := got.Set(tc.in)
			if tc.wantErr {
				require.Error(t, err)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tc.want, got)
			assert.Equal(t, tc.in, got.String())
		})
	}
}
