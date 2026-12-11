package tools

// The tools that add a thread to a conversation. Each reads the conversation, then sends one POST
// conversations/{id}/threads as the acting user, with the text as given: FreeScout stores the HTML as sent and cleans
// it when it shows or emails it.
//
// The read is for the conversation's CC list. FreeScout replaces that list with the request's cc, an empty one
// included, so a thread sent without the current list would empty it. A draft is treated as a reply and makes the
// conversation pending unless it carries a status, so the draft sends the current one.
//
// Drafts and replies may carry files from the attachment folder (see attachments.go), sent in the same request.

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"github.com/google/jsonschema-go/jsonschema"

	"github.com/Chi-teck/fs-mcp/internal/freescout"
)

// maxText is the most characters of a note's or a reply's text.
const maxText = 100000

const addNoteDescription = "Add an internal note to a conversation. " +
	"Notes are not sent to the customer, but FreeScout may notify team members by email. " +
	"Text is HTML with simple tags: <p>, <br>, <b>, <i>, <ul>, <ol>, <li>, <a>."

const createDraftDescription = "Save a reply to the customer as a draft, for a person to review and send from FreeScout. " +
	"Nothing is sent. " +
	"Text is HTML with simple tags: <p>, <br>, <b>, <i>, <ul>, <ol>, <li>, <a>. " +
	"Do not sign it: FreeScout adds the mailbox signature when the reply is sent. " +
	"Each call adds a new draft."

const sendReplyDescription = "Send a reply to the customer by email. " +
	"This cannot be undone: prefer create_draft unless the user asked for the reply to be sent. " +
	"The reply goes to the conversation's customer and its CC list. " +
	"Text is HTML with simple tags: <p>, <br>, <b>, <i>, <ul>, <ol>, <li>, <a>. " +
	"Do not sign it: FreeScout adds the mailbox signature. " +
	"status sets the conversation's status; without it FreeScout makes the conversation pending."

type addNoteArgs struct {
	ConversationID int    `json:"conversation_id" jsonschema:"Conversation"`
	Text           string `json:"text" jsonschema:"Note text, HTML"`
}

type createDraftArgs struct {
	ConversationID int      `json:"conversation_id" jsonschema:"Conversation"`
	Text           string   `json:"text" jsonschema:"Reply text, HTML"`
	Attachments    []string `json:"attachments,omitempty" jsonschema:"File paths in the attachment folder"`
}

type sendReplyArgs struct {
	ConversationID int      `json:"conversation_id" jsonschema:"Conversation"`
	Text           string   `json:"text" jsonschema:"Reply text, HTML"`
	Status         *string  `json:"status,omitempty" jsonschema:"Conversation status after the reply"`
	Attachments    []string `json:"attachments,omitempty" jsonschema:"File paths in the attachment folder"`
}

// textSchema returns the input schema of a tool that adds text to a conversation, its argument rules added.
func textSchema[T any]() *jsonschema.Schema {
	s := schemaFor[T]()
	ids(s, "conversation_id")
	length(s, "text", 1, maxText)
	return s
}

// createDraftSchema returns create_draft's input schema: the text's rules and the attachments'.
func createDraftSchema() *jsonschema.Schema {
	s := textSchema[createDraftArgs]()
	items(s, "attachments", 0, maxAttachments)
	length(s, "attachments", 1, maxPath)
	return s
}

// sendReplySchema returns send_reply's input schema: the statuses a reply can set (spam is update_conversation's) and
// the attachments' rules.
func sendReplySchema() *jsonschema.Schema {
	s := textSchema[sendReplyArgs]()
	enum(s, "status", "active", "pending", "closed")
	items(s, "attachments", 0, maxAttachments)
	length(s, "attachments", 1, maxPath)
	return s
}

// checkText refuses a text that is only whitespace (Unicode's, as strings.TrimSpace counts it). FreeScout trims every
// request string and turns an empty one into null, so it would store an empty thread.
func checkText(text string) error {
	if strings.TrimSpace(text) == "" {
		return errors.New("text cannot be only whitespace.")
	}
	return nil
}

// readConversation reads conversation id before a write. A failure here is definite: nothing was written.
func (h *handlers) readConversation(ctx context.Context, id int) (freescout.Conversation, error) {
	var c freescout.Conversation
	if err := h.client.Get(ctx, "conversations/"+strconv.Itoa(id), nil, &c); err != nil {
		return c, restate(err, conversationNotFound(id))
	}
	return c, nil
}

// addThread adds t to conversation id and returns the new thread. A 403 and a 404 are restated as for every tool.
// A failure that leaves the outcome unknown says that FreeScout may have added the thread anyway (what, such as "the
// reply may have been sent"), so that the model checks before it repeats a write. Such a failure is one without an
// answer (a timeout, a cancelled call, a dropped connection), a server error, or a success without the thread. A 413
// for a thread with attachments says that the files are too large for this server: the web server or PHP in front of
// FreeScout refused the request's size.
func (h *handlers) addThread(ctx context.Context, id int, t freescout.NewThread, what string) (freescout.Thread, error) {
	created, err := h.client.CreateThread(ctx, id, t)
	var e *freescout.Error
	if errors.As(err, &e) && (e.Status == 0 || e.Status >= 500 || e.Status/100 == 2) {
		return created, &restated{strings.TrimSuffix(err.Error(), ".") + "; " + what + " anyway: check with get_conversation before trying again.", err}
	}
	if errors.As(err, &e) && e.Status == http.StatusRequestEntityTooLarge && len(t.Attachments) > 0 {
		return created, &restated{"The attachments are too large for this FreeScout server (413).", err}
	}
	if err != nil {
		return created, restate(err, conversationNotFound(id))
	}
	return created, nil
}

func (h *handlers) addNote(ctx context.Context, a addNoteArgs) (string, error) {
	if err := checkText(a.Text); err != nil {
		return "", err
	}
	c, err := h.readConversation(ctx, a.ConversationID)
	if err != nil {
		return "", err
	}
	t, err := h.addThread(ctx, a.ConversationID, freescout.NewThread{Type: "note", Text: a.Text, User: h.me.ID, CC: c.CC}, "the note may have been added")
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("Note added to conversation %d (thread %d).", a.ConversationID, t.ID), nil
}

func (h *handlers) createDraft(ctx context.Context, a createDraftArgs) (string, error) {
	if err := checkText(a.Text); err != nil {
		return "", err
	}
	files, err := h.readAttachments(a.Attachments)
	if err != nil {
		return "", err
	}
	c, err := h.readConversation(ctx, a.ConversationID)
	if err != nil {
		return "", err
	}
	t, err := h.addThread(ctx, a.ConversationID,
		freescout.NewThread{Type: "message", State: "draft", Text: a.Text, User: h.me.ID, Status: c.Status, CC: c.CC, Attachments: files}, "the draft may have been saved")
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("Draft saved in conversation %d (thread %d); nothing was sent.%s\nOpen it at %s",
		a.ConversationID, t.ID, attachmentsLine(files), h.client.WebURL("conversation/"+strconv.Itoa(a.ConversationID))), nil
}

func (h *handlers) sendReply(ctx context.Context, a sendReplyArgs) (string, error) {
	if err := checkText(a.Text); err != nil {
		return "", err
	}
	files, err := h.readAttachments(a.Attachments)
	if err != nil {
		return "", err
	}
	c, err := h.readConversation(ctx, a.ConversationID)
	if err != nil {
		return "", err
	}
	t, err := h.addThread(ctx, a.ConversationID,
		freescout.NewThread{Type: "message", Text: a.Text, User: h.me.ID, Status: valueOr(a.Status, ""), CC: c.CC, Attachments: files}, "the reply may have been sent")
	if err != nil {
		return "", err
	}

	// The recipients are the thread's own, as FreeScout stored them. oneLine: FreeScout's text never starts a line.
	var recipients []string
	if to := oneLine(strings.Join(t.To, ", ")); to != "" {
		recipients = append(recipients, "to "+to)
	}
	if cc := oneLine(strings.Join(t.CC, ", ")); cc != "" {
		recipients = append(recipients, "cc "+cc)
	}
	out := fmt.Sprintf("Reply sent in conversation %d (thread %d)", a.ConversationID, t.ID)
	if len(recipients) > 0 {
		out += " " + strings.Join(recipients, ", ")
	}
	out += "; FreeScout emails it from its queue."
	out += attachmentsLine(files)
	if a.Status != nil {
		out += "\nStatus: " + *a.Status + "."
	}
	return out, nil
}
