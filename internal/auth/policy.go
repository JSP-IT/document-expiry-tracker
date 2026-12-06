package auth

import "github.com/JSP-IT/document-expiry-tracker/internal/store"

// The permission rules, in one place:
//
//   - Viewers read documents and export reports.
//   - Editors also create, edit, renew and archive documents and manage categories.
//   - Administrators also delete documents, manage users and change settings.
//   - A confidential document is visible only to administrators and to its responsible person, and only they
//     may change it (the responsible person only with an editor role).

// CanView reports whether u may see document d.
func CanView(u store.User, d store.Document) bool {
	if !u.Active {
		return false
	}
	return !d.Confidential || u.Role == store.RoleAdmin || d.ResponsibleID == u.ID
}

// CanEdit reports whether u may change, renew or archive document d.
func CanEdit(u store.User, d store.Document) bool {
	if !CanView(u, d) {
		return false
	}
	return u.Role == store.RoleAdmin || u.Role == store.RoleEditor
}

// CanCreate reports whether u may add documents.
func CanCreate(u store.User) bool {
	return u.Active && (u.Role == store.RoleAdmin || u.Role == store.RoleEditor)
}

// CanDelete reports whether u may delete document d permanently.
func CanDelete(u store.User, d store.Document) bool {
	return u.Active && u.Role == store.RoleAdmin
}

// CanSetConfidential reports whether u may mark documents confidential or clear the mark. Editors may, but only
// on documents they are responsible for (the form checks the responsible person they choose).
func CanSetConfidential(u store.User) bool { return CanCreate(u) }

// CanManageCategories reports whether u may add, change and delete categories.
func CanManageCategories(u store.User) bool { return CanCreate(u) }

// CanManageUsers reports whether u may manage users and settings.
func CanManageUsers(u store.User) bool { return u.Active && u.Role == store.RoleAdmin }

// ViewerOf returns the store viewer for u: whose confidential documents are visible.
func ViewerOf(u store.User) store.Viewer {
	return store.Viewer{UserID: u.ID, Admin: u.Role == store.RoleAdmin}
}
