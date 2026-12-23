package testutil

import "testing"

var stopPostgres = func() {}

// Suite is a testing.M that stops the Postgres server the package's tests share.
type Suite struct{ *testing.M }

func (s Suite) Run() int {
	code := s.M.Run()
	stopPostgres()
	return code
}
