package factorio

import "testing"

// The claim is what keeps two starts that both saw "not running" from
// launching two processes.
func TestClaimStart(t *testing.T) {
	var s Server

	first, ok := s.ClaimStart()
	if !ok {
		t.Fatal("first claim refused")
	}
	if _, ok := s.ClaimStart(); ok {
		t.Fatal("second claim granted while the first start is launching")
	}

	// a stale release (an older start that returned) leaves a newer claim alone
	s.ReleaseStart(first - 1)
	if _, ok := s.ClaimStart(); ok {
		t.Fatal("stale release freed the claim")
	}

	// once Factorio runs the claim is done, but the server is busy
	s.Running = true
	s.startClaim = 0
	if _, ok := s.ClaimStart(); ok {
		t.Fatal("claim granted while running")
	}

	// a failed start frees the server
	s.Running = false
	second, ok := s.ClaimStart()
	if !ok {
		t.Fatal("claim refused on an idle server")
	}
	s.ReleaseStart(second)
	if _, ok := s.ClaimStart(); !ok {
		t.Fatal("claim refused after release")
	}
}
