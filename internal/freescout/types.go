package freescout

import (
	"context"
	"encoding/json"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strconv"
)

// User is a FreeScout user as users/me and the users list return it. first_name and last_name are NOT NULL in
// FreeScout's users table, so they are strings; an unset one is "".
type User struct {
	ID        int     `json:"id"`
	FirstName string  `json:"firstName"`
	LastName  string  `json:"lastName"`
	Email     string  `json:"email"`
	Role      string  `json:"role"`      // "admin" or "user"
	JobTitle  *string `json:"jobTitle"`  // null or "" when not set
	Available *bool   `json:"available"` // false while away (Out of Office module)
}

// Mailbox is a mailbox as the mailboxes list returns it.
type Mailbox struct {
	ID    int    `json:"id"`
	Name  string `json:"name"`
	Email string `json:"email"`
}

// Folder is a mailbox folder as the folders list returns it.
type Folder struct {
	ID          int    `json:"id"`
	Name        string `json:"name"`   // from the folder's type, in the instance's language
	UserID      *int   `json:"userId"` // null for a shared folder; a user's or a team's ID for a personal one
	ActiveCount int    `json:"activeCount"`
	TotalCount  int    `json:"totalCount"`
}

// Person is a user or a customer as the API embeds one in another entity, such as a conversation's customer or
// assignee. A name or email the API sends as null decodes as "", which the tools leave out like an empty one.
type Person struct {
	ID        int    `json:"id"`
	FirstName string `json:"firstName"`
	LastName  string `json:"lastName"`
	Email     string `json:"email"`
}

// Conversation is a conversation as the conversations list and GET conversations/{id} return it: the fields the
// tools show. Strings the API sends as null decode as "".
type Conversation struct {
	ID       int    `json:"id"`
	Number   *int   `json:"number"` // the number FreeScout shows: the ID, unless the instance sets APP_CUSTOM_NUMBER
	Type     string `json:"type"`   // email, phone or chat
	Subject  string `json:"subject"`
	Status   string `json:"status"` // active, pending, closed or spam
	State    string `json:"state"`  // published, draft or deleted
	Priority struct {
		ID   int    `json:"id"`   // the level's key, which PUT conversations/{id} takes
		Name string `json:"name"` // set per instance; "" when the instance has no priority levels
	} `json:"priority"`
	MailboxID            int     `json:"mailboxId"`
	Customer             *Person `json:"customer"` // null for a new conversation's draft
	Assignee             *Person `json:"assignee"` // null when unassigned
	CreatedAt            string  `json:"createdAt"`
	UpdatedAt            string  `json:"updatedAt"`
	ClosedAt             string  `json:"closedAt"`     // stays set after the conversation is reopened
	ClosedByUser         *Person `json:"closedByUser"` // null unless closed by a user
	ThreadsCount         int     `json:"threadsCount"`
	Preview              string  `json:"preview"`
	CustomerWaitingSince struct {
		Time            string `json:"time"`            // null on a new conversation's draft
		LatestReplyFrom string `json:"latestReplyFrom"` // customer, user or ""
	} `json:"customerWaitingSince"`
	CC       Emails `json:"cc"`
	BCC      Emails `json:"bcc"`
	Embedded struct {
		Tags    []Tag    `json:"tags"`    // only with embed=tags
		Threads []Thread `json:"threads"` // only with embed=threads; newest first
	} `json:"_embedded"`
}

// Thread is a conversation's thread as GET conversations/{id} embeds it. Strings the API sends as null decode as "".
type Thread struct {
	ID     int    `json:"id"`
	Type   string `json:"type"`  // customer, message, note, lineitem or chat
	State  string `json:"state"` // published or draft
	Action struct {
		Text string `json:"text"` // what a lineitem did, in the instance's language
	} `json:"action"`
	Body      string  `json:"body"` // HTML
	CreatedBy *Person `json:"createdBy"`
	To        Emails  `json:"to"`
	CC        Emails  `json:"cc"`
	BCC       Emails  `json:"bcc"`
	CreatedAt string  `json:"createdAt"`
	Embedded  struct {
		Attachments []Attachment `json:"attachments"`
	} `json:"_embedded"`
}

// Attachment is a thread's attachment.
type Attachment struct {
	ID       int    `json:"id"`
	FileName string `json:"fileName"` // as the sender named it
	// FileURL downloads the file without a session or an API key (its query carries a token): it never goes into a
	// tool result, an error or a log line.
	FileURL  string `json:"fileUrl"`
	MimeType string `json:"mimeType"`
	Size     *int64 `json:"size"` // bytes; null when FreeScout did not record it
}

// Emails is a list of email addresses. FreeScout sends a list as an object of index to address when it lost an
// element when storing it ({"0": "a@example.com", "2": "b@example.com"}); both forms decode, in index order.
type Emails []string

func (e *Emails) UnmarshalJSON(data []byte) error {
	var list []string
	if err := json.Unmarshal(data, &list); err == nil {
		*e = list
		return nil
	}
	var byIndex map[int]string // encoding/json parses the keys as numbers
	if err := json.Unmarshal(data, &byIndex); err != nil {
		return err
	}
	*e = nil
	for _, k := range slices.Sorted(maps.Keys(byIndex)) {
		*e = append(*e, byIndex[k])
	}
	return nil
}

// Tag is a conversation's tag.
type Tag struct {
	Name string `json:"name"`
}

// Customer is a customer's profile, as GET customers/{id} and the customers list return it. Strings the API sends
// as null decode as "".
type Customer struct {
	ID        int    `json:"id"`
	FirstName string `json:"firstName"`
	LastName  string `json:"lastName"`
	Company   string `json:"company"`
	JobTitle  string `json:"jobTitle"`
	Notes     string `json:"notes"`
	CreatedAt string `json:"createdAt"`
	UpdatedAt string `json:"updatedAt"`
	Embedded  struct {
		Emails         []Contact `json:"emails"`
		Phones         []Contact `json:"phones"`
		Websites       []Contact `json:"websites"`
		SocialProfiles []Contact `json:"social_profiles"`
		Address        Address   `json:"address"`
	} `json:"_embedded"`
}

// Contact is one of a customer's emails, phones, websites or social profiles. Websites have no type; an email's type
// may be "".
type Contact struct {
	Value string `json:"value"`
	Type  string `json:"type"`
}

// Address is a customer's postal address; each part may be null.
type Address struct {
	Address string `json:"address"`
	City    string `json:"city"`
	State   string `json:"state"`
	Zip     string `json:"zip"`
	Country string `json:"country"`
}

// Page is the paging part of a list: the fields fs-mcp uses. (The API also sends size and number, the page
// asked for; callers know both.)
type Page struct {
	TotalElements int `json:"totalElements"`
	TotalPages    int `json:"totalPages"`
}

// NewThread is the body of POST conversations/{id}/threads: a note, a draft or a reply that the acting user adds.
type NewThread struct {
	Type        string          `json:"type"`                  // note, or message for a reply or a draft
	State       string          `json:"state,omitempty"`       // draft for a draft; left out for a published thread
	Text        string          `json:"text"`                  // HTML, as given
	User        int             `json:"user"`                  // the acting user: a personal key can act only as its owner
	Status      string          `json:"status,omitempty"`      // the conversation's status after a reply or a draft; left out, FreeScout makes it pending
	CC          []string        `json:"cc,omitempty"`          // the conversation's CC list: FreeScout replaces it with this one, empty included
	Attachments []NewAttachment `json:"attachments,omitempty"` // files to attach, sent in base64
}

// NewAttachment is a file sent with a new thread. FreeScout stores it under FileName, replacing some characters
// (such as spaces) with underscores.
type NewAttachment struct {
	FileName string `json:"fileName"`
	MimeType string `json:"mimeType"`
	Data     []byte `json:"data"` // the file's bytes; encoding/json sends them in base64
}

// ConversationUpdate is the body of PUT conversations/{id}: the acting user, then only the fields to change, in the
// order FreeScout applies them. A field left empty is left out and stays as it is.
type ConversationUpdate struct {
	ByUser    int             `json:"byUser"` // the acting user: a personal key can act only as its owner
	Subject   string          `json:"subject,omitempty"`
	Priority  string          `json:"priority,omitempty"` // a level's name or ID, as given
	Status    string          `json:"status,omitempty"`
	AssignTo  json.RawMessage `json:"assignTo,omitempty"` // a user ID, or null, which unassigns; left out when empty
	MailboxID int             `json:"mailboxId,omitempty"`
}

// Me returns the user who owns the API key: GET users/me.
func (c *Client) Me(ctx context.Context) (User, error) {
	var u User
	if err := c.Get(ctx, "users/me", nil, &u); err != nil {
		return User{}, err
	}
	if u.ID == 0 { // a page that is not FreeScout's answer, or an answer without an ID
		return User{}, notExpectedError(http.StatusOK, "GET users/me")
	}
	return u, nil
}

// CreateThread adds t to conversation id: POST conversations/{id}/threads, which FreeScout answers with 201 and the
// new thread. An answer without the thread's ID fails as one that is not JSON does. A thread with attachments gets
// LongTimeout: its files make the request large.
func (c *Client) CreateThread(ctx context.Context, id int, t NewThread) (Thread, error) {
	path := "conversations/" + strconv.Itoa(id) + "/threads"
	send := c.Send
	if len(t.Attachments) > 0 {
		send = c.SendLong
	}
	var created Thread
	if err := send(ctx, http.MethodPost, path, t, &created); err != nil {
		return Thread{}, err
	}
	if created.ID == 0 {
		return Thread{}, notExpectedError(http.StatusCreated, "POST "+path)
	}
	return created, nil
}

// GetPage fetches one page of a list: the items under _embedded.<key> and the page numbers. The caller sets page
// and pageSize in query.
func GetPage[T any](ctx context.Context, c *Client, path string, query url.Values, key string) ([]T, Page, error) {
	var list struct {
		Embedded map[string]json.RawMessage `json:"_embedded"`
		Page     Page                       `json:"page"`
	}
	if err := c.Get(ctx, path, query, &list); err != nil {
		return nil, Page{}, err
	}
	raw, ok := list.Embedded[key]
	var items []T
	if !ok || json.Unmarshal(raw, &items) != nil {
		return nil, Page{}, notExpectedError(http.StatusOK, "GET "+path)
	}
	return items, list.Page, nil
}

// GetAll fetches a whole list: pages 1 to totalPages, each with pageSize=100, query kept.
func GetAll[T any](ctx context.Context, c *Client, path string, query url.Values, key string) ([]T, error) {
	q := url.Values{}
	maps.Copy(q, query)
	q.Set("pageSize", "100")
	var all []T
	for n := 1; ; n++ {
		q.Set("page", strconv.Itoa(n))
		items, page, err := GetPage[T](ctx, c, path, q, key)
		if err != nil {
			return nil, err
		}
		all = append(all, items...)
		if n >= page.TotalPages {
			return all, nil
		}
	}
}
