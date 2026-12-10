package tools

import (
	"context"
	"net/url"
	"strconv"
	"strings"

	"github.com/google/jsonschema-go/jsonschema"

	"github.com/Chi-teck/fs-mcp/internal/freescout"
)

const searchConversationsDescription = "Find conversations by mailbox, folder, status, assignee, customer, tag, subject or date. " +
	"Returns a short summary of each, most recently updated first, with paging. " +
	"Without status it searches every status, so a search by customer finds their whole history. " +
	"There is no search in message text: subject matches part of the subject, customer_email must be a whole address, customer_phone matches part of a number. " +
	"Read a conversation with get_conversation."

// previewLength is how many characters of a conversation's preview a search shows.
const previewLength = 150

type searchConversationsArgs struct {
	MailboxID     *int     `json:"mailbox_id,omitempty" jsonschema:"Mailbox, from list_mailboxes"`
	FolderID      *int     `json:"folder_id,omitempty" jsonschema:"Folder, from list_mailboxes; Mine and Starred match nothing: use assignee"`
	Status        []string `json:"status,omitempty" jsonschema:"Default: every status"`
	Assignee      *string  `json:"assignee,omitempty" jsonschema:"Assigned user or team"`
	CustomerID    *int     `json:"customer_id,omitempty" jsonschema:"Customer, from search_customers"`
	CustomerEmail *string  `json:"customer_email,omitempty" jsonschema:"Whole address; case does not matter"`
	CustomerPhone *string  `json:"customer_phone,omitempty" jsonschema:"Part of a phone number"`
	Tag           *string  `json:"tag,omitempty" jsonschema:"Tag name"`
	Subject       *string  `json:"subject,omitempty" jsonschema:"Part of the subject"`
	CreatedSince  *string  `json:"created_since,omitempty" jsonschema:"Created after this time: RFC 3339 with an offset, or a date"`
	UpdatedSince  *string  `json:"updated_since,omitempty" jsonschema:"Updated after this time: RFC 3339 with an offset, or a date"`
	Sort          *string  `json:"sort,omitempty" jsonschema:"Order, default updated; newest and oldest go by creation time"`
	Page          *int     `json:"page,omitempty" jsonschema:"Page, default 1"`
	Limit         *int     `json:"limit,omitempty" jsonschema:"Conversations per page, default 25"`
}

// searchConversationsSchema returns search_conversations' input schema, its argument rules added.
func searchConversationsSchema() *jsonschema.Schema {
	s := schemaFor[searchConversationsArgs]()
	ids(s, "mailbox_id", "folder_id", "customer_id")
	items(s, "status", 1, 4)
	enum(s, "status", "active", "pending", "closed", "spam") // the API ignores an unknown status and returns every status
	assigneeArg(s, "assignee")
	length(s, "customer_email", 3, 254)
	length(s, "customer_phone", 3, 30)
	length(s, "tag", 1, 100)
	length(s, "subject", 1, 200)
	enum(s, "sort", "updated", "newest", "oldest") // the API ignores an unknown sortField
	between(s, "page", 1, maxPage)
	between(s, "limit", 1, 100)
	return s
}

// searchConversations finds conversations by the arguments given, each sent as is, and shows one page of them.
func (h *handlers) searchConversations(ctx context.Context, a searchConversationsArgs) (string, error) {
	q := url.Values{"embed": {"tags"}}
	if a.MailboxID != nil {
		q.Set("mailboxId", strconv.Itoa(*a.MailboxID))
	}
	if a.FolderID != nil {
		q.Set("folderId", strconv.Itoa(*a.FolderID))
	}
	if a.Status != nil {
		q.Set("status", strings.Join(a.Status, ","))
	}
	if a.Assignee != nil {
		q.Set("assignedTo", h.assigneeID(*a.Assignee)) // nobody is an empty assignedTo, which finds unassigned conversations
	}
	if a.CustomerID != nil {
		q.Set("customerId", strconv.Itoa(*a.CustomerID))
	}
	setQuery(q, "customerEmail", a.CustomerEmail)
	setQuery(q, "customerPhone", a.CustomerPhone)
	setQuery(q, "tag", a.Tag)
	setQuery(q, "subject", a.Subject)
	for _, since := range []struct {
		name, key string
		value     *string
	}{{"created_since", "createdSince", a.CreatedSince}, {"updated_since", "updatedSince", a.UpdatedSince}} {
		if since.value == nil {
			continue
		}
		utc, err := sinceArg(since.name, *since.value)
		if err != nil {
			return "", err
		}
		q.Set(since.key, utc)
	}
	switch valueOr(a.Sort, "updated") {
	case "updated":
		q.Set("sortField", "updatedAt")
		q.Set("sortOrder", "desc")
	case "newest":
		q.Set("sortField", "createdAt")
		q.Set("sortOrder", "desc")
	case "oldest":
		q.Set("sortField", "createdAt")
		q.Set("sortOrder", "asc")
	}
	page := valueOr(a.Page, 1)
	q.Set("page", strconv.Itoa(page))
	q.Set("pageSize", strconv.Itoa(valueOr(a.Limit, 25)))

	conversations, p, err := freescout.GetPage[freescout.Conversation](ctx, h.client, "conversations", q, "conversations")
	if err != nil {
		return "", restate(err, listNotFound)
	}
	return searchResult("conversations", conversations, p, page, conversationRecord), nil
}

// conversationRecord writes a conversation as a search shows it. A draft or deleted conversation says so in a State
// line; lines without a value are left out.
func conversationRecord(b *strings.Builder, c freescout.Conversation) {
	conversationID(b, c.ID, c.Number)
	field(b, "Subject", c.Subject)
	field(b, "Status", c.Status)
	if c.State != "" && c.State != "published" {
		field(b, "State", c.State)
	}
	field(b, "Mailbox", strconv.Itoa(c.MailboxID))
	if c.Customer != nil { // a new conversation's draft has none
		field(b, "Customer", person(*c.Customer))
	}
	field(b, "Assignee", assigneeText(c.Assignee))
	tags := make([]string, len(c.Embedded.Tags))
	for i, t := range c.Embedded.Tags {
		tags[i] = t.Name
	}
	field(b, "Tags", strings.Join(tags, ", "))
	field(b, "Created", localTime(c.CreatedAt))
	field(b, "Updated", localTime(c.UpdatedAt))
	field(b, "Threads", strconv.Itoa(c.ThreadsCount))
	field(b, "Preview", preview(c.Preview))
}

// preview returns a conversation's preview with whitespace collapsed, cut after previewLength characters with "…".
func preview(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > previewLength {
		return string(r[:previewLength]) + "…"
	}
	return s
}
