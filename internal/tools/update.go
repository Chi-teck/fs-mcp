package tools

// update_conversation reads the conversation, then sends only what differs from it: PUT conversations/{id} for the
// status, assignee, priority, subject and mailbox, and PUT conversations/{id}/tags when the tags change. The tags
// request replaces every tag of the conversation, so the tool merges the added and removed names into the list it
// read. Nothing is sent for a value that is already set, and a call that changes nothing sends no write at all.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/google/jsonschema-go/jsonschema"

	"github.com/Chi-teck/fs-mcp/internal/freescout"
)

// maxTags is the most tags a call adds or removes; maxTag is the longest tag name.
const (
	maxTags = 20
	maxTag  = 100
)

const updateConversationDescription = "Change a conversation's status, assignee, priority, subject or mailbox, and add or remove tags. " +
	"Only what is given changes; tags not named stay as they are. " +
	"assignee is me, nobody, or a user ID from list_users; FreeScout emails the new assignee, depending on their settings. " +
	"Priority names (such as Normal or High) are set per FreeScout instance. " +
	"Values that are already set are reported as unchanged."

type updateConversationArgs struct {
	ConversationID int      `json:"conversation_id" jsonschema:"Conversation"`
	Status         *string  `json:"status,omitempty" jsonschema:"New status"`
	Assignee       *string  `json:"assignee,omitempty" jsonschema:"New assignee"`
	Priority       *string  `json:"priority,omitempty" jsonschema:"Priority name or ID"`
	Subject        *string  `json:"subject,omitempty" jsonschema:"New subject"`
	MailboxID      *int     `json:"mailbox_id,omitempty" jsonschema:"Move to this mailbox"`
	AddTags        []string `json:"add_tags,omitempty" jsonschema:"Tags to add"`
	RemoveTags     []string `json:"remove_tags,omitempty" jsonschema:"Tags to remove"`
}

// updateConversationSchema returns update_conversation's input schema.
func updateConversationSchema() *jsonschema.Schema {
	s := schemaFor[updateConversationArgs]()
	ids(s, "conversation_id", "mailbox_id")
	// FreeScout turns a status it does not know into active, so the enum is the only check.
	enum(s, "status", "active", "pending", "closed", "spam")
	assigneeArg(s, "assignee")
	length(s, "priority", 1, 50)
	length(s, "subject", 1, 255)
	for _, name := range []string{"add_tags", "remove_tags"} {
		items(s, name, 0, maxTags)
		length(s, name, 1, maxTag)
		prop(s, name).UniqueItems = true
	}
	return s
}

// who words an assignee, given as a user ID or "" for nobody.
func who(id string) string {
	if id == "" {
		return "nobody"
	}
	return "user " + id
}

// isDigits reports whether s is one or more ASCII digits: how FreeScout tells a priority's ID from its name.
func isDigits(s string) bool {
	return s != "" && strings.Trim(s, "0123456789") == ""
}

// sameTag returns a function that reports whether a tag name is name, ignoring case: FreeScout stores tag names in
// lower case.
func sameTag(name string) func(string) bool {
	return func(other string) bool { return strings.EqualFold(name, other) }
}

func (h *handlers) updateConversation(ctx context.Context, a updateConversationArgs) (string, error) {
	if a.Status == nil && a.Assignee == nil && a.Priority == nil && a.Subject == nil && a.MailboxID == nil &&
		len(a.AddTags) == 0 && len(a.RemoveTags) == 0 {
		return "", errors.New("At least one of status, assignee, priority, subject, mailbox_id, add_tags and remove_tags is required.")
	}
	for _, t := range a.AddTags {
		if slices.ContainsFunc(a.RemoveTags, sameTag(t)) {
			return "", fmt.Errorf("Tag %s is in both add_tags and remove_tags.", oneLine(t))
		}
	}

	id := a.ConversationID
	path := "conversations/" + strconv.Itoa(id)
	var c freescout.Conversation
	if err := h.client.Get(ctx, path, url.Values{"embed": {"tags"}}, &c); err != nil {
		return "", restate(err, conversationNotFound(id))
	}

	// Each given field that differs goes into update and into changed; one that is set already goes into unchanged.
	// The fields are checked in the order FreeScout applies them.
	update := freescout.ConversationUpdate{ByUser: h.me.ID}
	var changed, unchanged []string
	differs := false
	record := func(same bool, change, keep string) bool {
		if same {
			unchanged = append(unchanged, keep)
			return false
		}
		changed = append(changed, change)
		differs = true
		return true
	}
	if a.Subject != nil {
		if record(*a.Subject == c.Subject,
			`subject "`+oneLine(c.Subject)+`" → "`+oneLine(*a.Subject)+`"`, `subject already "`+oneLine(c.Subject)+`"`) {
			update.Subject = *a.Subject
		}
	}
	if a.Priority != nil {
		p, now, same := *a.Priority, oneLine(*a.Priority), false
		if isDigits(p) {
			n, err := strconv.Atoi(p) // an ID too large for an int is not the current one; the API answers 400
			same, now = err == nil && n == c.Priority.ID, "ID "+now
		} else {
			same = strings.EqualFold(p, c.Priority.Name)
		}
		if record(same, "priority "+oneLine(c.Priority.Name)+" → "+now, "priority already "+oneLine(c.Priority.Name)) {
			update.Priority = p
		}
	}
	if a.Status != nil {
		if record(*a.Status == c.Status, "status "+oneLine(c.Status)+" → "+*a.Status, "status already "+oneLine(c.Status)) {
			update.Status = *a.Status
		}
	}
	if a.Assignee != nil {
		want := h.assigneeID(*a.Assignee)
		current := ""
		if c.Assignee != nil {
			current = strconv.Itoa(c.Assignee.ID)
		}
		if record(want == current, "assignee "+who(current)+" → "+who(want), "assignee already "+who(current)) {
			update.AssignTo = json.RawMessage(want)
			if want == "" {
				update.AssignTo = json.RawMessage("null")
			}
		}
	}
	if a.MailboxID != nil {
		if record(*a.MailboxID == c.MailboxID,
			fmt.Sprintf("mailbox %d → %d", c.MailboxID, *a.MailboxID), fmt.Sprintf("mailbox already %d", c.MailboxID)) {
			update.MailboxID = *a.MailboxID
		}
	}

	// The tags request lists the whole result, never null: FreeScout fails on it.
	merged := make([]string, 0, len(c.Embedded.Tags)+len(a.AddTags))
	for _, t := range c.Embedded.Tags {
		merged = append(merged, t.Name)
	}
	var added, removed []string
	for _, t := range a.AddTags {
		if slices.ContainsFunc(merged, sameTag(t)) {
			unchanged = append(unchanged, "tag "+oneLine(t)+" already there")
			continue
		}
		merged = append(merged, t)
		added = append(added, oneLine(t))
	}
	for _, t := range a.RemoveTags {
		i := slices.IndexFunc(merged, sameTag(t))
		if i < 0 {
			unchanged = append(unchanged, "tag "+oneLine(t)+" was not there")
			continue
		}
		merged = slices.Delete(merged, i, i+1)
		removed = append(removed, oneLine(t))
	}
	tagsChange := len(added) > 0 || len(removed) > 0

	if !differs && !tagsChange {
		return fmt.Sprintf("Conversation %d already has these values; nothing changed.", id), nil
	}

	if differs {
		if err := h.client.Send(ctx, http.MethodPut, path, update, nil); err != nil {
			return "", restate(err, conversationNotFound(id))
		}
	}
	fields := strings.Join(changed, "; ")
	if tagsChange {
		if err := h.client.Send(ctx, http.MethodPut, path+"/tags", map[string][]string{"tags": merged}, nil); err != nil {
			err = restate(err, conversationNotFound(id))
			if differs {
				return "", &restated{"Changed: " + fields + ".\nChanging the tags failed: " + err.Error(), err}
			}
			return "", err
		}
		if len(added) > 0 {
			changed = append(changed, "tags added: "+strings.Join(added, ", "))
		}
		if len(removed) > 0 {
			changed = append(changed, "tags removed: "+strings.Join(removed, ", "))
		}
	}

	out := fmt.Sprintf("Conversation %d updated.\nChanged: %s.", id, strings.Join(changed, "; "))
	if len(unchanged) > 0 {
		out += "\nUnchanged: " + strings.Join(unchanged, "; ") + "."
	}
	return out, nil
}
