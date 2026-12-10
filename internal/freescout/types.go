package freescout

import (
	"context"
	"encoding/json"
	"maps"
	"net/http"
	"net/url"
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

// Conversation is a conversation as the conversations list returns it with embed=tags: the fields the tools show.
// Strings the API sends as null decode as "".
type Conversation struct {
	ID           int     `json:"id"`
	Number       *int    `json:"number"` // the number FreeScout shows: the ID, unless the instance sets APP_CUSTOM_NUMBER
	Subject      string  `json:"subject"`
	Status       string  `json:"status"` // active, pending, closed or spam
	State        string  `json:"state"`  // published, draft or deleted
	MailboxID    int     `json:"mailboxId"`
	Customer     *Person `json:"customer"` // null for a new conversation's draft
	Assignee     *Person `json:"assignee"` // null when unassigned
	CreatedAt    string  `json:"createdAt"`
	UpdatedAt    string  `json:"updatedAt"`
	ThreadsCount int     `json:"threadsCount"`
	Preview      string  `json:"preview"`
	Embedded     struct {
		Tags []Tag `json:"tags"` // only with embed=tags
	} `json:"_embedded"`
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
