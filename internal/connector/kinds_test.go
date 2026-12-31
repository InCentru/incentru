// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package connector

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/InCentru/incentru/contract"
)

// Every bundled action that takes something away, or that can. An action that belongs here and is
// missing needs removes or turns_off.
const takesAway = `
confluence/archive_pages turned_off
entra_id/delete_group removed
entra_id/delete_user removed
entra_id/disable_user turned_off
entra_id/group_remove_member removed
entra_id/remove_group_owner removed
entra_id/remove_guest removed
entra_id/remove_license removed
entra_id/remove_sign_in_method removed
entra_id/turn_off_device turned_off
gitea/delete_user removed
gitea/remove_from_team removed
gitea/suspend_user turned_off
github/cancel_invitation removed
github/remove_from_team removed
github/remove_member removed
gitlab/block_user turned_off
gitlab/remove_from_group removed
google_workspace/delete_group removed
google_workspace/delete_org_unit removed
google_workspace/delete_room removed
google_workspace/delete_user removed
google_workspace/group_remove_member removed
google_workspace/remove_app_password removed
google_workspace/remove_connected_app removed
google_workspace/remove_file_share removed
google_workspace/remove_group_alias removed
google_workspace/remove_mail_delegate removed
google_workspace/remove_mail_filter removed
google_workspace/remove_send_as removed
google_workspace/remove_shared_drive_member removed
google_workspace/remove_user_alias removed
google_workspace/suspend_user turned_off
google_workspace/turn_off_forwarding turned_off
google_workspace/turn_off_imap_pop turned_off
google_workspace/turn_off_two_step turned_off
grafana/delete_user removed
grafana/disable_user turned_off
grafana/remove_from_org removed
grafana/remove_from_team removed
grafana/remove_silence removed
http/request any
keycloak/delete_user removed
keycloak/disable_user turned_off
keycloak/group_remove_member removed
keycloak/remove_realm_role removed
ldap/delete removed
ldap/delete_folder removed
ldap/delete_group removed
ldap/disable turned_off
ldap/group_remove_member removed
matrix/deactivate_user turned_off
matrix/remove_from_room removed
mattermost/archive_channel turned_off
mattermost/deactivate_user turned_off
mattermost/remove_from_channel removed
mattermost/remove_from_team removed
nextcloud/delete_user removed
nextcloud/disable_app turned_off
nextcloud/disable_user turned_off
nextcloud/remove_from_group removed
nextcloud/remove_share removed
okta/deactivate_user turned_off
okta/delete_user removed
okta/group_remove_member removed
okta/remove_from_app removed
okta/suspend_user turned_off
redmine/delete_user removed
redmine/lock_user turned_off
redmine/remove_from_group removed
redmine/remove_project_member removed
scim/deactivate_user turned_off
scim/delete_user removed
scim/remove_from_group removed
servicenow/deactivate_user turned_off
servicenow/remove_from_group removed
slack/archive_channel turned_off
slack/delete_scheduled_message removed
slack/remove_from_channel removed
snipe_it/delete_user removed
sql/delete_rows removed
sql/execute any
woocommerce/delete_coupon removed
wordpress/delete_comment removed
wordpress/delete_media removed
wordpress/remove_user removed
zendesk/archive_article turned_off
zendesk/delete_user removed
zendesk/remove_from_group removed
zendesk/suspend_user turned_off
`

func TestTheKindsOfTheBundledActions(t *testing.T) {
	files, err := filepath.Glob(filepath.Join("modules", "*", "connector.json"))
	if err != nil || len(files) == 0 {
		t.Fatal(files, err)
	}
	var got []string
	for _, f := range files {
		raw, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		m, err := contract.Parse(raw)
		if err != nil {
			t.Fatal(f, err)
		}
		for _, k := range m.ActionKeys() {
			kind, sure := m.Actions[k].Kind(k, nil)
			if !sure {
				kind = "any"
			}
			if kind == contract.KindRemoved || kind == contract.KindTurnedOff || kind == "any" {
				got = append(got, fmt.Sprintf("%s/%s %s", m.Key, k, kind))
			}
		}
	}
	if all := strings.Join(got, "\n"); all != strings.TrimSpace(takesAway) {
		t.Errorf("the actions that take something away are\n%s", all)
	}
}
