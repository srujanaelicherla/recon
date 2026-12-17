package workspaces

import "testing"

func TestRoleMatrix(t *testing.T) {
	if !CanUpdateSettings(RoleOwner) || !CanUpdateSettings(RoleAdministrator) {
		t.Fatal("owners and administrators should update settings")
	}
	if CanUpdateSettings(RoleAccountant) || CanUpdateSettings(RoleViewer) {
		t.Fatal("accountants and viewers should not update settings")
	}
	if !CanManageMembers(RoleOwner) || CanManageMembers(RoleAdministrator) {
		t.Fatal("only the owner should manage members")
	}
	if !CanEnqueueJob(RoleAccountant) || CanEnqueueJob(RoleViewer) {
		t.Fatal("accountants enqueue jobs and viewers do not")
	}
}
