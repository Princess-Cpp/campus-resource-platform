package dev

import (
	"testing"

	"campus-resource-platform/backend/internal/identity"
)

func TestStaffBindingRequiresCurrentBaseRole(t *testing.T) {
	d := Directory{Staff: []StaffBinding{{UserID: "staff-1", RequiredRole: "operator", Permissions: []string{"workorder.dispatch"}}}}
	principal := identity.Principal{ID: "staff-1", Roles: []string{"operator"}}
	if !d.actor(principal).Can("workorder.dispatch") {
		t.Fatal("matching base role did not enable dispatch")
	}
	principal.Roles = []string{"student"}
	if d.actor(principal).Can("workorder.dispatch") {
		t.Fatal("dispatch survived revocation of the required role")
	}
}
