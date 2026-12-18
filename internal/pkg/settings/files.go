package settings

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"busypeople.tech/server/internal/pkg/i18n"
)

const (
	// FilesCategory is the category key for file-upload settings.
	FilesCategory Key = "files"
	// FilesMaxUploadSize defines the largest single upload accepted, in bytes.
	// Setting type: int64.
	FilesMaxUploadSize Key = "files.max_upload_size"
	// FilesAllowedMimeTypes defines the comma-separated allowlist of accepted
	// media types. An empty value allows everything except the hard-coded
	// deny list. Entries may end with "/*" to allow a whole tree.
	// Setting type: string.
	FilesAllowedMimeTypes Key = "files.allowed_mime_types"
	// FilesThumbnailsEnabled defines whether thumbnails are generated for
	// uploaded images.
	// Setting type: bool.
	FilesThumbnailsEnabled Key = "files.thumbnails_enabled"
	// FilesThumbnailWidths defines the comma-separated thumbnail widths, in
	// pixels, generated for each uploaded image.
	// Setting type: string.
	FilesThumbnailWidths Key = "files.thumbnail_widths"
	// FilesUploadURLSecret is the secret signing upload links, generated
	// at the first start.
	// Setting type: string.
	//nolint:gosec // It's not hardcoded.
	FilesUploadURLSecret Key = "files.upload_url_secret"
	// FilesUploadURLDuration defines how long an upload link stays valid.
	// Setting type: duration.
	FilesUploadURLDuration Key = "files.upload_url_duration"
)

// validateThumbnailWidths rejects a widths list that would produce no
// usable thumbnail. Each entry must be a positive integer; the list may
// be empty, which simply disables generation without touching the
// separate enabled flag.
func validateThumbnailWidths(value string) error {
	for part := range strings.SplitSeq(value, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		w, err := strconv.Atoi(part)
		if err != nil {
			return fmt.Errorf("invalid thumbnail width %q: %w", part, err)
		}
		if w <= 0 {
			return fmt.Errorf("invalid thumbnail width %q: must be greater than zero", part)
		}
	}
	return nil
}

//nolint:funlen // Settings init is verbose but simple.
func init() {
	if err := RegisterCategory(
		CategoryRegisterParams{
			Key: FilesCategory,
			Title: i18n.DefaultLocale.GetC(
				SETTING_CATEGORY_TITLE_CONTEXT,
				"Files",
			),
			Description: i18n.DefaultLocale.GetC(
				SETTING_CATEGORY_DESCRIPTION_CONTEXT,
				"User-uploaded files settings",
			),
		},
	); err != nil {
		panic(err)
	}

	if err := Register(
		RegisterParams{
			Key:      FilesMaxUploadSize,
			Category: FilesCategory,
			Default:  int64(104857600), // 100 MiB
			Public:   true,
			Title: i18n.DefaultLocale.GetC(
				SETTING_TITLE_CONTEXT,
				"Maximum upload size",
			),
			Description: i18n.DefaultLocale.GetC(
				SETTING_DESCRIPTION_CONTEXT,
				"Largest accepted size, in bytes, for a single uploaded file",
			),
			Validator: func(_ context.Context, _ *Instance, value any) error {
				v, _ := value.(int64)
				if v <= 0 {
					return errors.New("maximum upload size must be greater than zero")
				}
				return nil
			},
		},
		RegisterParams{
			Key:      FilesAllowedMimeTypes,
			Category: FilesCategory,
			Default:  "",
			Public:   true,
			Title: i18n.DefaultLocale.GetC(
				SETTING_TITLE_CONTEXT,
				"Allowed media types",
			),
			Description: i18n.DefaultLocale.GetC(
				SETTING_DESCRIPTION_CONTEXT,
				"Comma-separated list of accepted media types (empty allows all but the built-in deny list); a trailing /* allows a whole tree, like image/*",
			),
		},
		RegisterParams{
			Key:      FilesThumbnailsEnabled,
			Category: FilesCategory,
			Default:  true,
			Public:   true,
			Title: i18n.DefaultLocale.GetC(
				SETTING_TITLE_CONTEXT,
				"Generate thumbnails",
			),
			Description: i18n.DefaultLocale.GetC(
				SETTING_DESCRIPTION_CONTEXT,
				"Should scaled-down previews be generated for uploaded images",
			),
		},
		RegisterParams{
			Key:      FilesThumbnailWidths,
			Category: FilesCategory,
			Default:  "128,512",
			Public:   true,
			Title: i18n.DefaultLocale.GetC(
				SETTING_TITLE_CONTEXT,
				"Thumbnail widths",
			),
			Description: i18n.DefaultLocale.GetC(
				SETTING_DESCRIPTION_CONTEXT,
				"Comma-separated widths, in pixels, generated for each uploaded image",
			),
			Validator: func(_ context.Context, _ *Instance, value any) error {
				v, _ := value.(string)
				return validateThumbnailWidths(v)
			},
		},
		RegisterParams{
			Key:       FilesUploadURLSecret,
			Category:  FilesCategory,
			Default:   "",
			Sensitive: true,
			Title: i18n.DefaultLocale.GetC(
				SETTING_TITLE_CONTEXT,
				"Upload link secret",
			),
			Description: i18n.DefaultLocale.GetC(
				SETTING_DESCRIPTION_CONTEXT,
				"Secret signing the links apps upload a file's content to, generated at the first start",
			),
			Warning: i18n.DefaultLocale.GetC(
				SETTING_WARNING_CONTEXT,
				"Changing this value will invalidate all the upload links given out",
			),
		},
		RegisterParams{
			Key:      FilesUploadURLDuration,
			Category: FilesCategory,
			Default:  time.Hour,
			Public:   true,
			Title: i18n.DefaultLocale.GetC(
				SETTING_TITLE_CONTEXT,
				"Upload link duration",
			),
			Description: i18n.DefaultLocale.GetC(
				SETTING_DESCRIPTION_CONTEXT,
				"How long a link to upload a file's content stays valid",
			),
			Validator: func(_ context.Context, _ *Instance, value any) error {
				v, _ := value.(time.Duration)
				if v < time.Minute || v > 24*time.Hour {
					return errors.New("upload link duration must be between one minute and a day")
				}
				return nil
			},
		},
	); err != nil {
		panic(err)
	}
}
