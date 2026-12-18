package files

import (
	"encoding/hex"
	"time"

	"busypeople.tech/server/internal/pkg/db/repository"
	filesPkg "busypeople.tech/server/internal/pkg/files"
	"busypeople.tech/server/pkg/numbers"
	"busypeople.tech/server/pkg/slicesteroid"
	"busypeople.tech/server/pkg/types"
)

// FileOutput represents a file in REST responses.
//
// Size is the measured length once the bytes have landed and the
// announced one while the file is still pending, so a client always sees
// the figure its quota is being charged for.
type FileOutput struct {
	ID          types.IDV7            `json:"id"`
	Name        string                `json:"name"                   description:"File display name"`
	MimeType    string                `json:"mime_type"              description:"Media type of the content"`
	Status      repository.FileStatus `json:"status"                 description:"Lifecycle status of the file"`
	Size        uint64                `json:"size"                   description:"Size of the content in bytes"`
	ContentHash string                `json:"content_hash,omitempty" description:"Hex-encoded SHA-256 of the content, once uploaded"`
	Width       *uint32               `json:"width,omitempty"        description:"Pixel width of the original image, when the file is a decodable image"`
	Height      *uint32               `json:"height,omitempty"       description:"Pixel height of the original image, when the file is a decodable image"`
	Variants    []VariantOutput       `json:"variants"               description:"Derived renditions of the file"                                         validate:"required"`
	CreatedAt   time.Time             `json:"created_at"             description:"Date the file was registered"`
	UploadedAt  *time.Time            `json:"uploaded_at,omitempty"  description:"Date the content was uploaded"`
}

// FilesOutput represents a paginated list of files in REST responses.
//
//nolint:revive // Name convention for resources
type FilesOutput struct {
	List []FileOutput `json:"list" description:"List of files" validate:"required"`
}

// VariantOutput represents a derived rendition in REST responses.
type VariantOutput struct {
	Kind     repository.FileVariantKind `json:"kind"      description:"Kind of rendition"`
	Width    uint32                     `json:"width"     description:"Width of the rendition in pixels"`
	Height   uint32                     `json:"height"    description:"Height of the rendition in pixels"`
	MimeType string                     `json:"mime_type" description:"Media type of the rendition"`
	Size     uint64                     `json:"size"      description:"Size of the rendition in bytes"`
}

func getFileOutput(f *filesPkg.File, variants []*filesPkg.Variant) FileOutput {
	size := f.SizeBytes()
	if !f.IsReady() {
		size = f.DeclaredBytes()
	}

	out := FileOutput{
		ID:         f.ID(),
		Name:       f.Name(),
		MimeType:   f.MimeType(),
		Status:     f.Status(),
		Size:       numbers.Unsigned[uint64](size),
		Variants:   slicesteroid.Map(variants, getVariantOutput),
		CreatedAt:  f.CreatedAt(),
		UploadedAt: f.UploadedAt(),
	}
	if width, height, ok := f.Dimensions(); ok {
		out.Width = numbers.UnsignedPTR[uint32](&width)
		out.Height = numbers.UnsignedPTR[uint32](&height)
	}
	if sum := f.ContentHash(); len(sum) > 0 {
		out.ContentHash = hex.EncodeToString(sum)
	}
	return out
}

func getVariantOutput(v *filesPkg.Variant) VariantOutput {
	return VariantOutput{
		Kind:     v.Kind(),
		Width:    numbers.Unsigned[uint32](v.Width()),
		Height:   numbers.Unsigned[uint32](v.Height()),
		MimeType: v.MimeType(),
		Size:     numbers.Unsigned[uint64](v.SizeBytes()),
	}
}
