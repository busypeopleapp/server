package mcp

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/documents"
	"busypeople.tech/server/internal/pkg/files"
	"busypeople.tech/server/internal/pkg/oauth"
	"busypeople.tech/server/pkg/types"
)

// MaxInlineUpload is the largest file upload_file takes, in bytes: its
// content travels, in base64, in the model's context. create_upload takes
// larger ones.
const MaxInlineUpload = 5 << 20

// uploadPath is where upload links point, under the API's public URL: the
// files resource's PUT /uploads/{token}.
const uploadPath = "/files/uploads/"

// UploadFileInput uploads a file, its content in the call.
type UploadFileInput struct {
	Name     string `json:"name"      jsonschema:"the file's name, with its extension, like mockup.png"`
	MimeType string `json:"mime_type" jsonschema:"the file's media type, like image/png or application/pdf: checked against the content"`
	Content  string `json:"content"   jsonschema:"the file's content in base64 (standard alphabet, padded or not), 5 MiB at most once decoded: use create_upload for larger files"`
}

// CreateUploadInput registers a file whose content is sent apart.
type CreateUploadInput struct {
	Name     string `json:"name"      jsonschema:"the file's name, with its extension, like recording.mp4"`
	MimeType string `json:"mime_type" jsonschema:"the file's media type, like video/mp4: checked against the content"`
	Size     int64  `json:"size"      jsonschema:"the content's exact size in bytes: the upload is refused past it"`
}

// GetFileInput reads a file of the workspace.
type GetFileInput struct {
	File string `json:"file" jsonschema:"the file's id"`
}

// FileRef is a file of the workspace, and how to put it in Markdown.
type FileRef struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	MimeType string `json:"mime_type"`
	Size     int64  `json:"size"             jsonschema:"in bytes: the declared size until the file is ready"`
	Status   string `json:"status"           jsonschema:"pending until its content is uploaded, then ready"`
	Width    int32  `json:"width,omitempty"  jsonschema:"an image's width, in pixels"`
	Height   int32  `json:"height,omitempty" jsonschema:"an image's height, in pixels"`
	// Image tells the file shows as an image in pages, task descriptions
	// and comments; any other file is an attachment.
	Image    bool   `json:"image"    jsonschema:"whether the file shows as an image (PNG, JPEG, GIF or WebP with known dimensions); other files are attachments"`
	Markdown string `json:"markdown" jsonschema:"what to write, alone in its paragraph, to show the file in a page, a task description or a comment, once ready"`
}

// CreateUploadOutput is a registered file and where to send its content.
type CreateUploadOutput struct {
	File      FileRef `json:"file"`
	UploadURL string  `json:"upload_url" jsonschema:"send the content there with an HTTP PUT, the raw bytes as the body; works once, without other credentials"`
	ExpiresAt string  `json:"expires_at" jsonschema:"when the upload URL stops working (RFC 3339)"`
}

// registerFileTools adds the tools that upload and read files.
func (h *Handler) registerFileTools(full, read *sdk.Server) {
	addTool(h, full, read, toolSpec{
		name:  "upload_file",
		title: "Upload a file",
		description: "Uploads a file to the workspace, its content in base64 (5 MiB at most): an image to show " +
			"in a page, a task description or a comment, or any other file to attach to a page or a task " +
			"description. Returns the file and the Markdown that shows it, to write alone in its paragraph. " +
			"Larger files: create_upload.",
		write: true,
	}, h.uploadFile)
	addTool(h, full, read, toolSpec{
		name:  "create_upload",
		title: "Create an upload",
		description: "Registers a file of any size up to the instance's maximum and returns a single-use URL to " +
			"PUT its content to (the raw bytes as the body, no other credentials), for clients that can send " +
			"HTTP themselves, such as an agent with a shell. The file is ready once the PUT succeeds: get_file " +
			"tells. Returns the Markdown that shows it, valid once ready.",
		write: true,
	}, h.createUpload)
	addTool(h, full, read, toolSpec{
		name:        "get_file",
		title:       "Get a file",
		description: "Reads a file of the workspace: its name, type, size, whether its content is uploaded yet, and the Markdown that shows it.",
	}, h.getFile)
}

func (h *Handler) uploadFile(ctx context.Context, c *Caller, in UploadFileInput) (FileRef, *oauth.Target, error) {
	content, err := decodeBase64(in.Content)
	if err != nil {
		return FileRef{}, nil, err
	}
	f, err := h.files.Create(ctx, h.createParams(c, in.Name, in.MimeType, int64(len(content))))
	if err != nil {
		return FileRef{}, nil, fileError(err)
	}
	ready, err := h.files.Upload(ctx, f.ID(), bytes.NewReader(content))
	if err != nil {
		// The pending row holds a quota reservation: drop it now rather
		// than when the cleaner comes by.
		if errDelete := h.files.Delete(context.WithoutCancel(ctx), f.ID()); errDelete != nil {
			h.logger.Warn("failed to delete a file whose upload failed",
				zap.String("file_id", f.ID().String()), zap.Error(errDelete))
		}
		return FileRef{}, nil, fileError(err)
	}
	out, err := h.fileRef(ctx, c, ready)
	return out, fileTarget(ready), err
}

func (h *Handler) createUpload(
	ctx context.Context,
	c *Caller,
	in CreateUploadInput,
) (CreateUploadOutput, *oauth.Target, error) {
	if in.Size <= 0 {
		return CreateUploadOutput{}, nil, Invalid("give the content's size in bytes")
	}
	f, err := h.files.Create(ctx, h.createParams(c, in.Name, in.MimeType, in.Size))
	if err != nil {
		return CreateUploadOutput{}, nil, fileError(err)
	}
	token, expires, err := h.files.UploadToken(ctx, f)
	if err != nil {
		return CreateUploadOutput{}, nil, fmt.Errorf("failed to sign the upload link: %w", err)
	}
	ref, err := h.fileRef(ctx, c, f)
	if err != nil {
		return CreateUploadOutput{}, nil, err
	}
	return CreateUploadOutput{
		File:      ref,
		UploadURL: h.publicURL + uploadPath + token,
		ExpiresAt: expires.UTC().Format(time.RFC3339),
	}, fileTarget(f), nil
}

func (h *Handler) getFile(ctx context.Context, c *Caller, in GetFileInput) (FileRef, *oauth.Target, error) {
	id, err := parseID("file", in.File)
	if err != nil {
		return FileRef{}, nil, err
	}
	f, err := h.files.Get(ctx, id)
	if err != nil {
		return FileRef{}, nil, fileError(err)
	}
	// Only the files a page may show are read here: not those of a chat,
	// a call background, a profile picture or a custom emoji.
	if files.RequireInWorkspace(f, c.Workspace.ID()) != nil ||
		f.Chat().Valid || f.Background() || f.ProfilePicture() || f.Emoji() {
		return FileRef{}, nil, Invalid("no such file in this workspace")
	}
	out, err := h.fileRef(ctx, c, f)
	return out, fileTarget(f), err
}

// createParams registers a file of the workspace, uploaded by the user.
func (h *Handler) createParams(c *Caller, name, mimeType string, size int64) files.CreateParams {
	return files.CreateParams{
		Workspace:     c.Workspace.ID(),
		Uploader:      c.User.ID(),
		Name:          strings.TrimSpace(name),
		MimeType:      strings.TrimSpace(mimeType),
		DeclaredBytes: size,
	}
}

// fileRef describes a file, with the Markdown that shows it.
func (h *Handler) fileRef(ctx context.Context, c *Caller, f *files.File) (FileRef, error) {
	links, err := h.linkBase(ctx, c)
	if err != nil {
		return FileRef{}, fmt.Errorf("failed to read the link base: %w", err)
	}
	out := FileRef{
		ID:       f.ID().String(),
		Name:     f.Name(),
		MimeType: f.MimeType(),
		Size:     f.SizeBytes(),
		Status:   string(f.Status()),
	}
	if !f.IsReady() {
		out.Size = f.DeclaredBytes()
	}
	width, height, known := f.Dimensions()
	if known {
		out.Width, out.Height = width, height
	}
	// A pending image's dimensions are not read yet: its type tells.
	out.Image = files.IsInlineSafe(f.MimeType()) && (known || !f.IsReady())
	out.Markdown = fileMarkdown(links, f.ID(), f.Name(), out.Image)
	return out, nil
}

// fileMarkdown shows a file: `![name](link)` for an image,
// `[name](link)` for an attachment.
func fileMarkdown(links documents.LinkBase, id types.IDV7, name string, image bool) string {
	label := markdownLabel.Replace(name)
	if image {
		return "![" + label + "](" + links.FileLink(id) + ")"
	}
	return "[" + label + "](" + links.FileLink(id) + ")"
}

// markdownLabel escapes what would end a link's text, and keeps it on a
// line.
var markdownLabel = strings.NewReplacer(`\`, `\\`, `[`, `\[`, `]`, `\]`, "\n", " ", "\r", " ")

// decodeBase64 reads a file's content in base64, padded or not, refused
// past MaxInlineUpload.
func decodeBase64(s string) ([]byte, error) {
	s = strings.Join(strings.Fields(s), "")
	if s == "" {
		return nil, Invalid("give the file's content, in base64")
	}
	if base64.RawStdEncoding.DecodedLen(len(strings.TrimRight(s, "="))) > MaxInlineUpload {
		return nil, Invalid("the file is larger than 5 MiB: use create_upload")
	}
	content, err := base64.RawStdEncoding.DecodeString(strings.TrimRight(s, "="))
	if err != nil {
		return nil, Invalid("the content is not valid base64")
	}
	return content, nil
}

// fileTarget is what a file call acted on, for the history.
func fileTarget(f *files.File) *oauth.Target {
	return &oauth.Target{Type: "file", ID: f.ID().String(), Label: f.Name()}
}

// fileError tells the app why a file call failed, or keeps an unexpected
// error to log.
func fileError(err error) error {
	switch {
	case errors.Is(err, files.ErrNoSuchFile):
		return Invalid("no such file in this workspace")
	case errors.Is(err, files.ErrNameInvalid):
		return Invalid("give the file a name, 255 bytes at most")
	case errors.Is(err, files.ErrTooLarge):
		return Invalid("the file is larger than this instance accepts")
	case errors.Is(err, files.ErrQuota):
		return Denied("the workspace reached its storage quota")
	case errors.Is(err, files.ErrUnsupportedMIME):
		return Invalid("this media type is not accepted")
	case errors.Is(err, files.ErrContentMismatch):
		return Invalid("the content does not match its media type")
	case errors.Is(err, files.ErrNoStorage):
		return Denied("this workspace has no storage for files")
	default:
		return err
	}
}
