// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package connector

// InputSchema describes the input of each LDAP and Active Directory action.
func (LDAP) InputSchema(action string, _ bool) map[string]any {
	text := func(desc string) map[string]any { return map[string]any{"type": "string", "description": desc} }
	dn := func(desc string) map[string]any {
		return text(desc + ", such as CN=Ann Example,OU=People,DC=example,DC=org")
	}
	whole := func(desc string) map[string]any { return map[string]any{"type": "integer", "description": desc} }
	names := func(desc string) map[string]any {
		return map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": desc}
	}
	values := func(desc string) map[string]any {
		return map[string]any{"type": "object", "description": desc, "additionalProperties": map[string]any{
			"anyOf": []any{map[string]any{"type": "string"}, map[string]any{"type": "array", "items": map[string]any{"type": "string"}}},
		}}
	}
	scope := map[string]any{"type": "string", "enum": []string{"base", "level", "subtree"}, "default": "subtree",
		"description": "base: the base entry only; level: the entries directly under it; subtree: everything under it"}
	baseDN := text("where to search; the connection's base_dn when not given")

	var props map[string]any
	var required []string
	switch action {
	case "search":
		props = map[string]any{
			"filter":     text("an LDAP filter, such as (&(objectClass=person)(sn=Example)), with values escaped"),
			"base_dn":    baseDN,
			"scope":      scope,
			"attributes": names("the attributes to return; all when not given"),
			"size_limit": whole("the most entries to return (default 1000)"),
			"page_size":  whole("entries per page read from the directory (default 500)"),
		}
		required = []string{"filter"}
	case "add":
		props = map[string]any{
			"dn":           dn("the new entry's DN"),
			"object_class": names("the entry's object classes, such as [\"top\", \"person\", \"organizationalPerson\", \"inetOrgPerson\"]"),
			"attributes": values("the entry's attributes: attribute name to a value or a list of values, " +
				"such as {\"cn\": \"Ann Example\", \"sn\": \"Example\", \"mail\": [\"ann@example.org\"]}"),
		}
		props["object_class"].(map[string]any)["minItems"] = 1
		required = []string{"dn", "object_class"}
	case "modify":
		props = map[string]any{
			"dn": dn("the entry to change"),
			"changes": map[string]any{
				"type": "object", "minProperties": 1,
				"description": "attribute name to the change for it, such as " +
					"{\"title\": {\"op\": \"replace\", \"values\": [\"Engineer\"]}, \"mail\": {\"op\": \"add\", \"values\": [\"ann@example.org\"]}}",
				"additionalProperties": map[string]any{
					"type": "object",
					"properties": map[string]any{
						"op": map[string]any{"type": "string", "enum": []string{"replace", "add", "delete"},
							"description": "replace sets the attribute to values; add adds values; delete removes values, or the whole attribute when values is empty"},
						"values": names("the values"),
					},
					"required": []string{"op"},
				},
			},
		}
		required = []string{"dn", "changes"}
	case "delete", "unlock", "enable", "disable":
		props = map[string]any{"dn": dn("the entry")}
		required = []string{"dn"}
	case "move":
		props = map[string]any{
			"dn":            dn("the entry to move"),
			"new_parent_dn": text("the container to move it into, such as OU=Former staff,DC=example,DC=org"),
		}
		required = []string{"dn", "new_parent_dn"}
	case "set_password":
		props = map[string]any{
			"dn":       dn("the account"),
			"password": text("the new password"),
		}
		required = []string{"dn", "password"}
	case "group_add_member", "group_remove_member":
		props = map[string]any{
			"group_dn":  dn("the group"),
			"member_dn": dn("the member"),
		}
		required = []string{"group_dn", "member_dn"}
	case "find_available":
		props = map[string]any{
			"attribute": text("the attribute that must be unique, such as uid or sAMAccountName"),
			"candidate": text("the value to try first; then candidate2, candidate3, and so on"),
			"base_dn":   baseDN,
			"scope":     scope,
			"start":     whole("the first number appended to the candidate (default 2)"),
			"max_tries": whole("how many numbered values to try (default 100, at most 1000)"),
		}
		required = []string{"attribute", "candidate"}
	case "clone":
		props = map[string]any{
			"dn":     dn("the entry to copy"),
			"new_dn": dn("the new entry's DN"),
			"overrides": values("attributes to set on the copy instead of the source's values: " +
				"attribute name to a value or a list of values, such as {\"givenName\": \"Ben\", \"sn\": \"Example\"}"),
			"skip_attributes":    names("more attributes not to copy"),
			"replay_memberships": map[string]any{"type": "boolean", "description": "add the copy to the source's groups (default true)"},
		}
		required = []string{"dn", "new_dn"}
	default:
		return nil
	}
	return map[string]any{"type": "object", "properties": props, "required": required}
}
