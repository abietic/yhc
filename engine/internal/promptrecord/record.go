package promptrecord

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"regexp"

	"github.com/cloudwego/eino/schema"
	"github.com/abietic/yhc/engine/internal/mediastore"
)

const (
	// Version1 is the first ref-backed durable user-prompt codec.
	Version1 = 1
	// Kind is the transcript record kind owned by this codec.
	Kind = "user-prompt"

	maxParts      = 32
	maxTextBytes  = 1024 * 1024
	maxImages     = 20
	maxMediaBytes = 10 * 1024 * 1024
)

const (
	PartText  = "text"
	PartImage = "image"
)

var turnIDPattern = regexp.MustCompile(`^[A-Za-z0-9._:-]{1,128}$`)

// Record is one closed, ordered durable user prompt. It never contains media
// bytes, filesystem paths, digests, caller names, or transport provenance.
type Record struct {
	Version int    `json:"version"`
	TurnID  string `json:"turn_id"`
	Parts   []Part `json:"parts"`
}

// Part is a closed union. Exactly one payload must match Kind.
type Part struct {
	Kind  string     `json:"kind"`
	Text  *TextPart  `json:"text,omitempty"`
	Image *ImagePart `json:"image,omitempty"`
}

type TextPart struct {
	Text string `json:"text"`
}

type ImagePart struct {
	Ref    mediastore.Ref `json:"ref"`
	Detail string         `json:"detail"`
}

// Descriptor is the presentation-safe ordered projection of a durable prompt.
// It contains no media identity, digest, path, URI, or bytes.
type Descriptor struct {
	Parts []PartDescriptor
}

// PartDescriptor is a closed text/image presentation union.
type PartDescriptor struct {
	Kind  string
	Text  string
	Image *ImageDescriptor
}

// ImageDescriptor contains only bounded public image metadata.
type ImageDescriptor struct {
	MIMEType  string
	SizeBytes int64
	Width     int
	Height    int
	Detail    string
}

// UnmarshalJSON rejects unknown fields, trailing values, unsupported versions,
// malformed unions, duplicate media identities, and oversized text.
func (r *Record) UnmarshalJSON(data []byte) error {
	type wireRecord Record
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	var decoded wireRecord
	if err := decoder.Decode(&decoded); err != nil {
		return bounded("decode", err)
	}
	var trailing json.RawMessage
	if err := decoder.Decode(&trailing); !errors.Is(err, io.EOF) {
		return bounded("decode", err)
	}
	record := Record(decoded)
	if err := record.Validate(); err != nil {
		return err
	}
	*r = record
	return nil
}

// Validate enforces the complete version-1 durable shape.
func (r Record) Validate() error {
	if r.Version != Version1 {
		return bounded("unsupported_version", nil)
	}
	if !turnIDPattern.MatchString(r.TurnID) {
		return bounded("invalid_turn_identity", nil)
	}
	if len(r.Parts) == 0 || len(r.Parts) > maxParts {
		return bounded("invalid_parts", nil)
	}
	seenMedia := make(map[string]struct{})
	textBytes := 0
	imageCount := 0
	var mediaBytes int64
	for _, part := range r.Parts {
		switch part.Kind {
		case PartText:
			if part.Text == nil || part.Image != nil {
				return bounded("invalid_part_union", nil)
			}
			textBytes += len(part.Text.Text)
			if textBytes > maxTextBytes {
				return bounded("text_limit", nil)
			}
		case PartImage:
			if part.Image == nil || part.Text != nil {
				return bounded("invalid_part_union", nil)
			}
			if err := part.Image.Ref.Validate(); err != nil {
				return bounded("invalid_media_reference", err)
			}
			switch part.Image.Detail {
			case "auto", "low", "high":
			default:
				return bounded("invalid_image_detail", nil)
			}
			if _, exists := seenMedia[part.Image.Ref.MediaID]; exists {
				return bounded("duplicate_media_reference", nil)
			}
			seenMedia[part.Image.Ref.MediaID] = struct{}{}
			imageCount++
			if imageCount > maxImages ||
				mediaBytes > maxMediaBytes-part.Image.Ref.SizeBytes {
				return bounded("media_limit", nil)
			}
			mediaBytes += part.Image.Ref.SizeBytes
		default:
			return bounded("unknown_part_kind", nil)
		}
	}
	if imageCount == 0 {
		return bounded("missing_media_reference", nil)
	}
	return nil
}

// HasMedia reports whether the record owns ref-backed media.
func (r Record) HasMedia() bool {
	for _, part := range r.Parts {
		if part.Kind == PartImage && part.Image != nil {
			return true
		}
	}
	return false
}

// Describe returns the ordered presentation-safe prompt projection.
func (r Record) Describe() (Descriptor, error) {
	if err := r.Validate(); err != nil {
		return Descriptor{}, err
	}
	descriptor := Descriptor{Parts: make([]PartDescriptor, 0, len(r.Parts))}
	for _, part := range r.Parts {
		switch part.Kind {
		case PartText:
			descriptor.Parts = append(descriptor.Parts, PartDescriptor{
				Kind: PartText,
				Text: part.Text.Text,
			})
		case PartImage:
			descriptor.Parts = append(descriptor.Parts, PartDescriptor{
				Kind: PartImage,
				Image: &ImageDescriptor{
					MIMEType:  part.Image.Ref.MIMEType,
					SizeBytes: part.Image.Ref.SizeBytes,
					Width:     part.Image.Ref.Width,
					Height:    part.Image.Ref.Height,
					Detail:    part.Image.Detail,
				},
			})
		}
	}
	return descriptor, nil
}

// MediaRefs returns detached private refs in source-part order.
func (r Record) MediaRefs() ([]mediastore.Ref, error) {
	if err := r.Validate(); err != nil {
		return nil, err
	}
	refs := make([]mediastore.Ref, 0)
	for _, part := range r.Parts {
		if part.Kind == PartImage && part.Image != nil {
			refs = append(refs, part.Image.Ref)
		}
	}
	return refs, nil
}

// RewriteMediaRefs clones the record and replaces every private media identity.
// The replacement map is keyed only inside trusted lifecycle code.
func (r Record) RewriteMediaRefs(
	replacements map[string]mediastore.Ref,
) (Record, error) {
	if err := r.Validate(); err != nil {
		return Record{}, err
	}
	rewritten := r.Clone()
	for index := range rewritten.Parts {
		part := &rewritten.Parts[index]
		if part.Kind != PartImage || part.Image == nil {
			continue
		}
		replacement, ok := replacements[part.Image.Ref.MediaID]
		if !ok {
			return Record{}, bounded("missing_media_replacement", nil)
		}
		part.Image.Ref = replacement
	}
	if err := rewritten.Validate(); err != nil {
		return Record{}, err
	}
	return rewritten, nil
}

// Materialize resolves and revalidates every ref before returning any message.
// A failure clears already-resolved bytes and returns no partial prompt.
func (r Record) Materialize(
	ctx context.Context,
	store *mediastore.Store,
) (*schema.Message, error) {
	if err := r.Validate(); err != nil {
		return nil, err
	}
	if store == nil {
		return nil, bounded("store_unavailable", nil)
	}
	parts := make([]schema.MessageInputPart, 0, len(r.Parts))
	var content bytes.Buffer
	resolved := make([][]byte, 0)
	defer func() {
		for _, data := range resolved {
			clear(data)
		}
	}()
	for _, part := range r.Parts {
		switch part.Kind {
		case PartText:
			content.WriteString(part.Text.Text)
			parts = append(parts, schema.MessageInputPart{
				Type: schema.ChatMessagePartTypeText,
				Text: part.Text.Text,
			})
		case PartImage:
			data, err := store.Resolve(ctx, part.Image.Ref)
			if err != nil {
				return nil, bounded("resolve_media", err)
			}
			resolved = append(resolved, data)
			encoded := base64.StdEncoding.EncodeToString(data)
			parts = append(parts, schema.MessageInputPart{
				Type: schema.ChatMessagePartTypeImageURL,
				Image: &schema.MessageInputImage{
					MessagePartCommon: schema.MessagePartCommon{
						Base64Data: &encoded,
						MIMEType:   part.Image.Ref.MIMEType,
					},
					Detail: schema.ImageURLDetail(part.Image.Detail),
				},
			})
		}
	}
	return &schema.Message{
		Role:                  schema.User,
		Content:               content.String(),
		UserInputMultiContent: parts,
	}, nil
}

// Clone returns a detached value suitable for recorder tracking.
func (r Record) Clone() Record {
	cloned := Record{
		Version: r.Version,
		TurnID:  r.TurnID,
		Parts:   make([]Part, 0, len(r.Parts)),
	}
	for _, part := range r.Parts {
		next := Part{Kind: part.Kind}
		if part.Text != nil {
			text := *part.Text
			next.Text = &text
		}
		if part.Image != nil {
			image := *part.Image
			next.Image = &image
		}
		cloned.Parts = append(cloned.Parts, next)
	}
	return cloned
}

// Error is intentionally bounded: it never includes record data or media
// identifiers.
type Error struct {
	Category string
	Err      error
}

func (e *Error) Error() string {
	if e == nil {
		return "durable user prompt failed"
	}
	return fmt.Sprintf("durable user prompt failed: %s", e.Category)
}

func (e *Error) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.Err
}

func bounded(category string, err error) error {
	return &Error{Category: category, Err: err}
}
