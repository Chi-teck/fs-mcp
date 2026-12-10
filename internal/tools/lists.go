package tools

import (
	"context"
	"fmt"
	"net/url"
	"strconv"
	"strings"

	"github.com/Chi-teck/fs-mcp/internal/freescout"
)

const listMailboxesDescription = "List the mailboxes you can access, with their folders. Gives the mailbox and folder IDs that search_conversations takes. " +
	"Shows shared folders and your own (Mine, Starred); team folders are not listed: search by assignee to find a team's conversations."

const listUsersDescription = "List FreeScout users, to find IDs for assigning conversations. The list includes disabled users, teams and robot users, " +
	"which the API does not tell apart, and FreeScout accepts assigning to any of them, a disabled user included: check the name before assigning. " +
	"You are marked (you)."

// listNotFound is the 404 of a list request. The startup check passed, so the API module has been turned off since.
const listNotFound = "The FreeScout API is not available (404); check that the API & Webhooks module is active."

// listMailboxes lists the mailboxes the key can reach, each with the folders shared or the acting user's. Mailboxes
// are listed for the acting user; a failed folder request replaces that mailbox's folder lines with the error.
func (h *handlers) listMailboxes(ctx context.Context, _ struct{}) (string, error) {
	mailboxes, err := freescout.GetAll[freescout.Mailbox](ctx, h.client, "mailboxes", url.Values{"userId": {strconv.Itoa(h.me.ID)}}, "mailboxes")
	if err != nil {
		return "", restate(err, listNotFound)
	}
	if len(mailboxes) == 0 {
		return "No mailboxes found.", nil
	}
	var b strings.Builder
	fmt.Fprintf(&b, "Mailboxes: %d\n", len(mailboxes))
	for _, m := range mailboxes {
		b.WriteString("---\n")
		field(&b, "ID", strconv.Itoa(m.ID))
		field(&b, "Name", m.Name)
		field(&b, "Email", m.Email)
		folders, err := freescout.GetAll[freescout.Folder](ctx, h.client, "mailboxes/"+strconv.Itoa(m.ID)+"/folders", nil, "folders")
		if err != nil {
			field(&b, "Folder error", restate(err, fmt.Sprintf("Mailbox %d not found (404).", m.ID)).Error())
			continue
		}
		for _, f := range folders {
			// Every user has personal folders in every mailbox: keep the shared ones and the acting user's.
			if f.UserID == nil || *f.UserID == h.me.ID {
				field(&b, "Folder", fmt.Sprintf("%s (ID: %d, active: %d, total: %d)", f.Name, f.ID, f.ActiveCount, f.TotalCount))
			}
		}
	}
	return strings.TrimSuffix(b.String(), "\n"), nil
}

// listUsers lists every user, teams and robot users included, in the API's order.
func (h *handlers) listUsers(ctx context.Context, _ struct{}) (string, error) {
	users, err := freescout.GetAll[freescout.User](ctx, h.client, "users", nil, "users")
	if err != nil {
		return "", restate(err, listNotFound)
	}
	if len(users) == 0 {
		return "No users found.", nil
	}
	var b strings.Builder
	fmt.Fprintf(&b, "Users: %d\n", len(users))
	for _, u := range users {
		b.WriteString("---\n")
		id := strconv.Itoa(u.ID)
		if u.ID == h.me.ID {
			id += " (you)"
		}
		field(&b, "ID", id)
		field(&b, "Name", fullName(u.FirstName, u.LastName))
		field(&b, "Email", u.Email)
		field(&b, "Role", u.Role)
		if u.JobTitle != nil {
			field(&b, "Job title", *u.JobTitle)
		}
		if u.Available != nil && !*u.Available {
			field(&b, "Available", "no")
		}
	}
	return strings.TrimSuffix(b.String(), "\n"), nil
}
