package tools

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"

	"github.com/google/jsonschema-go/jsonschema"

	"github.com/Chi-teck/fs-mcp/internal/freescout"
	"github.com/Chi-teck/fs-mcp/internal/htmltext"
)

const searchConversationsDescription = "Find conversations by mailbox, folder, status, assignee, customer, tag, subject or date. " +
	"Returns a short summary of each, most recently updated first, with paging; its Messages line counts customer messages and sent replies only. " +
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
	field(b, "Tags", tagNames(c.Embedded.Tags))
	field(b, "Created", localTime(c.CreatedAt))
	field(b, "Updated", localTime(c.UpdatedAt))
	field(b, "Messages", strconv.Itoa(c.ThreadsCount)) // FreeScout leaves out notes, drafts and status changes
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

// tagNames joins a conversation's tag names.
func tagNames(tags []freescout.Tag) string {
	names := make([]string, len(tags))
	for i, t := range tags {
		names[i] = t.Name
	}
	return strings.Join(names, ", ")
}

const getConversationDescription = "Read one conversation: its details and its threads (customer messages, replies, notes, drafts, status changes) as plain text, oldest first. " +
	"Long conversations come in pages; page 1 holds the latest threads. " +
	"Takes the conversation ID, or the number FreeScout shows (#1234). " +
	"Lists attachments with their IDs; download_attachment downloads one. " +
	"A thread cut for length can be read with thread_id, up to 100,000 characters."

const (
	bodyLimit   = 4000   // characters of a thread's body in a page of threads
	threadLimit = 100000 // characters of the body that thread_id shows
)

type getConversationArgs struct {
	ConversationID *int `json:"conversation_id,omitempty" jsonschema:"Conversation ID"`
	Number         *int `json:"number,omitempty" jsonschema:"The number FreeScout shows, instead of the ID"`
	Page           *int `json:"page,omitempty" jsonschema:"Page of threads, default 1; 1 is the latest"`
	Limit          *int `json:"limit,omitempty" jsonschema:"Threads per page, default 10"`
	ThreadID       *int `json:"thread_id,omitempty" jsonschema:"Show only this thread, up to 100,000 characters"`
}

// getConversationSchema returns get_conversation's input schema, its argument rules added. Exactly one of
// conversation_id and number, and thread_id without page and limit, are the handler's rules.
func getConversationSchema() *jsonschema.Schema {
	s := schemaFor[getConversationArgs]()
	ids(s, "conversation_id", "number", "thread_id") // number is at least 1, like an ID
	between(s, "page", 1, maxPage)
	between(s, "limit", 1, 50)
	return s
}

// getConversation shows a conversation, found by its ID or its number: the header, then one page of its threads
// oldest first, or the one thread thread_id names. The API sends every thread in one response, newest first, so the
// tool pages them itself.
func (h *handlers) getConversation(ctx context.Context, a getConversationArgs) (string, error) {
	if (a.ConversationID == nil) == (a.Number == nil) {
		return "", errors.New("Exactly one of conversation_id and number is required.")
	}
	if a.ThreadID != nil && (a.Page != nil || a.Limit != nil) {
		return "", errors.New("thread_id cannot be combined with page or limit.")
	}

	var id int
	if a.Number != nil {
		q := url.Values{"number": {strconv.Itoa(*a.Number)}, "pageSize": {"1"}}
		found, _, err := freescout.GetPage[freescout.Conversation](ctx, h.client, "conversations", q, "conversations")
		if err != nil {
			return "", restate(err, listNotFound)
		}
		// The number is checked too: an API that ignored the filter would otherwise give another conversation.
		if len(found) == 0 || found[0].Number == nil || *found[0].Number != *a.Number {
			return "", fmt.Errorf("No conversation with number %d.", *a.Number)
		}
		id = found[0].ID
	} else {
		id = *a.ConversationID
	}
	var c freescout.Conversation
	if err := h.client.Get(ctx, "conversations/"+strconv.Itoa(id), url.Values{"embed": {"threads,tags"}}, &c); err != nil {
		return "", restate(err, conversationNotFound(id))
	}

	threads := c.Embedded.Threads // newest first
	host := h.client.Hostname()
	var b strings.Builder
	if a.ThreadID != nil {
		for i, t := range threads {
			if t.ID != *a.ThreadID {
				continue
			}
			conversationHeader(&b, c)
			fmt.Fprintf(&b, "Threads: %d (showing thread %d)\n", len(threads), len(threads)-i)
			writeThread(&b, t, host, true)
			return strings.TrimSuffix(b.String(), "\n"), nil
		}
		return "", fmt.Errorf("Conversation %d has no thread %d.", c.ID, *a.ThreadID)
	}

	page, limit := valueOr(a.Page, 1), valueOr(a.Limit, 10)
	n := len(threads)
	pages := max((n+limit-1)/limit, 1) // one page for none, as FreeScout counts an empty list
	if page > pages {
		return pastEnd(page, pages), nil
	}
	conversationHeader(&b, c)
	switch {
	case n == 0:
		b.WriteString("Threads: 0\n")
	case pages == 1:
		fmt.Fprintf(&b, "Threads: %d (oldest first)\n", n)
	default:
		fmt.Fprintf(&b, "Threads: %d (page %d of %d, oldest first)\n", n, page, pages)
		if page < pages {
			fmt.Fprintf(&b, "Older threads: page=%d\n", page+1)
		}
	}
	// Page 1 is the newest limit threads; each page is written from its oldest.
	from, to := (page-1)*limit, min(page*limit, n)
	for i := to - 1; i >= from; i-- {
		writeThread(&b, threads[i], host, false)
	}
	return strings.TrimSuffix(b.String(), "\n"), nil
}

// conversationHeader writes a conversation's details as get_conversation shows them; lines without a value are left
// out.
func conversationHeader(b *strings.Builder, c freescout.Conversation) {
	conversationID(b, c.ID, c.Number)
	field(b, "Subject", c.Subject)
	field(b, "Status", c.Status)
	if c.State != "" && c.State != "published" {
		field(b, "State", c.State)
	}
	field(b, "Priority", c.Priority.Name)
	field(b, "Mailbox", strconv.Itoa(c.MailboxID))
	field(b, "Type", c.Type)
	if c.Customer != nil { // a new conversation's draft has none
		field(b, "Customer", person(*c.Customer))
	}
	field(b, "Assignee", assigneeText(c.Assignee))
	field(b, "Tags", tagNames(c.Embedded.Tags))
	field(b, "CC", strings.Join(c.CC, ", "))
	field(b, "BCC", strings.Join(c.BCC, ", "))
	field(b, "Created", localTime(c.CreatedAt))
	field(b, "Updated", localTime(c.UpdatedAt))
	// closedAt stays set after a conversation is reopened, so the status decides.
	if c.Status == "closed" {
		closed := localTime(c.ClosedAt)
		if c.ClosedByUser != nil {
			closed += " by " + person(*c.ClosedByUser)
		}
		field(b, "Closed", strings.TrimSpace(closed))
	}
	if (c.Status == "active" || c.Status == "pending") && c.CustomerWaitingSince.Time != "" {
		waiting := localTime(c.CustomerWaitingSince.Time)
		if from := c.CustomerWaitingSince.LatestReplyFrom; from != "" {
			waiting += " (latest reply from " + from + ")"
		}
		field(b, "Waiting since", waiting)
	}
}

// writeThread writes a thread after a "---" line. A body is cut at bodyLimit characters, or at threadLimit when
// alone, the one thread of a thread_id view; the marker says how much was cut.
func writeThread(b *strings.Builder, t freescout.Thread, host string, alone bool) {
	b.WriteString("---\n")
	field(b, "ID", strconv.Itoa(t.ID))
	if t.Type == "lineitem" { // a status or assignee change: what happened and when, nothing else
		field(b, "Action", t.Action.Text)
		field(b, "Created", localTime(t.CreatedAt))
		return
	}
	field(b, "Type", threadType(t))
	field(b, "Created", localTime(t.CreatedAt))
	if t.CreatedBy != nil {
		field(b, "From", person(*t.CreatedBy))
	}
	if t.Type == "message" { // replies and drafts
		field(b, "To", strings.Join(t.To, ", "))
		field(b, "CC", strings.Join(t.CC, ", "))
		field(b, "BCC", strings.Join(t.BCC, ", "))
	}
	for _, a := range t.Embedded.Attachments {
		field(b, "Attachment", attachmentText(a)) // never its fileUrl: the token in it downloads the file without a key
	}
	limit := bodyLimit
	if alone {
		limit = threadLimit
	}
	text, more := cutText(htmltext.Text(t.Body, host), limit)
	if more > 0 {
		marker := fmt.Sprintf("[… %s: get_conversation with thread_id=%d shows the rest]", moreCharacters(more), t.ID)
		if alone {
			marker = fmt.Sprintf("[… %s not shown]", moreCharacters(more))
		}
		text += "\n" + marker
	}
	block(b, "Body", text)
}

// threadType names a thread's type for the model: customer is a customer message, message a reply, or a draft that
// is not sent yet. Any other type is shown as sent.
func threadType(t freescout.Thread) string {
	switch {
	case t.Type == "customer":
		return "customer message"
	case t.Type == "message" && t.State == "draft":
		return "draft reply, not sent"
	case t.Type == "message":
		return "reply"
	}
	return t.Type
}

// attachmentText shows an attachment as "receipt.png (ID: 71, image/png, 48 KB)", leaving out the type and the size
// when FreeScout has none.
func attachmentText(a freescout.Attachment) string {
	details := []string{fmt.Sprintf("ID: %d", a.ID)}
	if a.MimeType != "" {
		details = append(details, a.MimeType)
	}
	if a.Size != nil {
		details = append(details, sizeText(*a.Size))
	}
	return a.FileName + " (" + strings.Join(details, ", ") + ")"
}
