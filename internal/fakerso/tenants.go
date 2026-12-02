package fakerso

import "fmt"

// TenantNew is the id the first tenant a test creates gets.
const TenantNew = "00000001-0000-4000-8000-000000000001"

// tenant is one tenant of the account.
type tenant struct {
	id, name, region string
	roles            []string
	// listed says whether access tokens list the tenant: one made after the
	// token was issued is not listed until a new token is.
	listed bool
	// polls is how many status questions still answer SETTING_UP.
	polls int
	// failure is what the setup failed with; empty when it did not.
	failure  string
	blockers []map[string]any
}

// tenancy registers the tenants themselves: creating one, its setup and its
// deletion. The account starts with two that are ready.
func (s *Server) tenancy() {
	s.tenants = []*tenant{
		{id: TenantA, name: "acme", region: "REGION_ONE", roles: []string{"ADMIN"}, listed: true},
		{id: TenantB, name: "globex", region: "REGION_TWO", roles: []string{"VIEWER"}, listed: true},
	}

	s.Handle("createTenant", func(v map[string]any) (any, *Error) {
		s.mu.Lock()
		defer s.mu.Unlock()
		in := input(v)
		name, _ := in["name"].(string)
		if name == "" {
			return nil, &Error{Code: "VALIDATION_ERROR", Message: "A tenant needs a name"}
		}
		region, _ := in["region"].(string)
		if region == "" {
			region = "REGION_ONE"
		}
		created := 1
		for _, t := range s.tenants {
			if t.id != TenantA && t.id != TenantB {
				created++
			}
		}
		t := &tenant{
			id: fmt.Sprintf("%08d-0000-4000-8000-%012d", created, created), name: name, region: region, roles: []string{"ADMIN"},
			polls: s.TenantSetupPolls, failure: s.TenantSetupFailure,
		}
		s.tenants = append(s.tenants, t)
		return map[string]any{"id": t.id, "name": t.name, "region": t.region, "myRoles": t.roles}, nil
	})

	s.Handle("tenantStatus", func(v map[string]any) (any, *Error) {
		s.mu.Lock()
		defer s.mu.Unlock()
		t := s.tenant(str(v, "id"))
		if t == nil {
			return nil, notFound("Tenant", str(v, "id"))
		}
		state, message := "READY", ""
		network := map[string]any{"part": "network", "state": "READY", "detail": "198.51.100.0/24", "error": ""}
		switch {
		case t.polls > 0:
			t.polls--
			state, message = "SETTING_UP", "Waiting for: network"
			network["state"], network["detail"] = "PENDING", ""
		case t.failure != "":
			state, message = "FAILED", t.failure
			network["state"], network["detail"], network["error"] = "FAILED", "", t.failure
		}
		return map[string]any{
			"id": t.id, "name": t.name, "region": t.region, "state": state, "ready": state == "READY", "message": message, "selectable": t.listed,
			"parts": []map[string]any{{"part": "access", "state": "READY", "detail": "", "error": ""}, network},
		}, nil
	})

	// The two below are asked for the tenant of the request, which a handler
	// does not see: it is on the call the server recorded a moment ago.
	asked := func(field string) *tenant {
		for i := len(s.calls) - 1; i >= 0; i-- {
			if s.calls[i].Field == field {
				return s.tenant(s.calls[i].Tenant)
			}
		}
		return nil
	}
	s.Handle("tenantDeletionBlockers", func(map[string]any) (any, *Error) {
		s.mu.Lock()
		defer s.mu.Unlock()
		t := asked("tenantDeletionBlockers")
		if t == nil || !t.listed {
			return nil, &Error{Code: "FORBIDDEN", Message: "You are not a member of this tenant"}
		}
		if t.blockers == nil {
			return []map[string]any{}, nil
		}
		return t.blockers, nil
	})
	s.Handle("deleteTenant", func(v map[string]any) (any, *Error) {
		s.mu.Lock()
		defer s.mu.Unlock()
		t := asked("deleteTenant")
		if t == nil || !t.listed || t.id != str(v, "id") {
			return nil, &Error{Code: "FORBIDDEN", Message: "You are not a member of this tenant"}
		}
		if s.TenantDeletionOff {
			return nil, &Error{Code: "NOT_CONFIGURED", Message: "Deleting tenants is not enabled"}
		}
		if str(v, "confirm") != t.name {
			return nil, &Error{Code: "VALIDATION_ERROR", Message: "The confirmation does not match the tenant's name"}
		}
		if len(t.blockers) > 0 {
			return nil, &Error{Code: "CONFLICT", Message: "Tenant " + t.name + " still holds resources", Extensions: map[string]any{"blockers": t.blockers}}
		}
		for i, other := range s.tenants {
			if other == t {
				s.tenants = append(s.tenants[:i], s.tenants[i+1:]...)
			}
		}
		return true, nil
	})
}

// tenant finds a tenant by id. The caller holds the lock.
func (s *Server) tenant(id string) *tenant {
	for _, t := range s.tenants {
		if t.id == id {
			return t
		}
	}
	return nil
}

// memberships is what an access token lists. The caller holds the lock.
func (s *Server) memberships() []map[string]any {
	out := []map[string]any{}
	for _, t := range s.tenants {
		if t.listed {
			out = append(out, map[string]any{"id": t.id, "name": t.name, "region": t.region, "myRoles": t.roles})
		}
	}
	return out
}

// issued is called when a token is handed out: a new token lists every
// tenant the account belongs to by then.
func (s *Server) issued() {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, t := range s.tenants {
		t.listed = true
	}
}

// BlockTenant gives a tenant things it still holds, which stop its deletion.
// Each blocker has a kind and may have a count, names and a message. No
// blockers lets the deletion through again.
func (s *Server) BlockTenant(id string, blockers ...map[string]any) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if t := s.tenant(id); t != nil {
		t.blockers = blockers
	}
}

// LeaveOnlyTenant removes every tenant of the account but the given ones,
// for tests about an account with one tenant or none.
func (s *Server) LeaveOnlyTenant(ids ...string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	kept := s.tenants[:0]
	for _, t := range s.tenants {
		for _, id := range ids {
			if t.id == id {
				kept = append(kept, t)
			}
		}
	}
	s.tenants = kept
}
