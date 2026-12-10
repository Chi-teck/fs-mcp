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
