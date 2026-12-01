package satelliteexec

import "time"

// forgetTokensForTest drops every cached Vault token, standing in for leases
// that ended between deploys.
func (r *VaultResolver) forgetTokensForTest() {
	for _, session := range r.sessions {
		session.mu.Lock()
		session.token, session.expires = "", time.Time{}
		session.mu.Unlock()
	}
}
