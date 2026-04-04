package guardrails

import (
	"fmt"
	"strings"

	"github.com/tidwall/gjson"
	"github.com/tidwall/sjson"
)

// ImageBlock represents a single base64 image content block from an LLM request.
type ImageBlock struct {
	// MessageIndex is the index into the messages array.
	MessageIndex int
	// ContentIndex is the index within that message's content array.
	ContentIndex int
	// Base64Data is the raw base64-encoded image data (without the data:image/...;base64, prefix).
	Base64Data string
	// MimeType is the image MIME type (e.g. "image/jpeg").
	MimeType string
}

// ExtractImageBlocks parses an OpenAI Vision-format request body and returns all
// base64 image_url content blocks. Uses gjson for zero-copy path lookup — the
// rest of the JSON body is not parsed or modified.
//
// Expected message format:
//
//	{"messages": [{"content": [{"type": "image_url", "image_url": {"url": "data:image/jpeg;base64,..."}}]}]}
func ExtractImageBlocks(body []byte) []ImageBlock {
	var blocks []ImageBlock

	messages := gjson.GetBytes(body, "messages")
	if !messages.Exists() || !messages.IsArray() {
		return blocks
	}

	messages.ForEach(func(msgIdx, msgVal gjson.Result) bool {
		content := msgVal.Get("content")
		if !content.IsArray() {
			return true
		}

		content.ForEach(func(contentIdx, contentVal gjson.Result) bool {
			if contentVal.Get("type").String() != "image_url" {
				return true
			}
			url := contentVal.Get("image_url.url").String()
			if !strings.HasPrefix(url, "data:") {
				return true // external URL, skip
			}

			// Parse data:image/jpeg;base64,<data>
			rest := strings.TrimPrefix(url, "data:")
			semicolonIdx := strings.Index(rest, ";")
			if semicolonIdx < 0 {
				return true
			}
			mimeType := rest[:semicolonIdx]
			rest = rest[semicolonIdx+1:]
			if !strings.HasPrefix(rest, "base64,") {
				return true
			}
			b64Data := strings.TrimPrefix(rest, "base64,")

			blocks = append(blocks, ImageBlock{
				MessageIndex: int(msgIdx.Index), // raw position in the JSON array for sjson path
				ContentIndex: int(contentIdx.Index),
				Base64Data:   b64Data,
				MimeType:     mimeType,
			})
			return true
		})
		return true
	})

	return blocks
}

// IndexedImageBlock pairs an ImageBlock with its sequential extraction index.
type IndexedImageBlock struct {
	ImageBlock
	SeqIndex int // sequential index (0, 1, 2 ...) used to map back to gjson array positions
}

// ExtractImageBlocksIndexed returns image blocks with their array indices for sjson replacement.
// The array indices are integer positions within the messages / content arrays.
func ExtractImageBlocksIndexed(body []byte) []IndexedImageBlock {
	var blocks []IndexedImageBlock
	seq := 0

	messages := gjson.GetBytes(body, "messages")
	if !messages.Exists() || !messages.IsArray() {
		return blocks
	}

	messages.ForEach(func(mi, msgVal gjson.Result) bool {
		content := msgVal.Get("content")
		if !content.IsArray() {
			return true
		}
		content.ForEach(func(ci, contentVal gjson.Result) bool {
			if contentVal.Get("type").String() != "image_url" {
				return true
			}
			url := contentVal.Get("image_url.url").String()
			if !strings.HasPrefix(url, "data:") {
				return true
			}
			rest := strings.TrimPrefix(url, "data:")
			semicolonIdx := strings.Index(rest, ";")
			if semicolonIdx < 0 {
				return true
			}
			mimeType := rest[:semicolonIdx]
			rest = rest[semicolonIdx+1:]
			if !strings.HasPrefix(rest, "base64,") {
				return true
			}
			b64Data := strings.TrimPrefix(rest, "base64,")

			blocks = append(blocks, IndexedImageBlock{
				ImageBlock: ImageBlock{
					MessageIndex: int(mi.Index),
					ContentIndex: int(ci.Index),
					Base64Data:   b64Data,
					MimeType:     mimeType,
				},
				SeqIndex: seq,
			})
			seq++
			return true
		})
		return true
	})

	return blocks
}

// ReplaceImageBlocksWithText surgically replaces image_url content blocks with
// text blocks containing the masked document text. Uses sjson for path-based
// replacement so unmodified parts of the JSON body remain byte-for-byte identical
// (preserves key order, float precision, etc.).
//
// replacements maps the sequential block index (from ExtractImageBlocksIndexed) to
// the replacement text, e.g. "[Document: pan_card]\nMasked extracted text here."
func ReplaceImageBlocksWithText(body []byte, replacements map[int]string) ([]byte, error) {
	result := body

	// We iterate in reverse order so that sjson index-based paths stay valid
	// after each replacement (earlier indices shift; later ones don't).
	// Build a list of (messageIdx, contentIdx, replacementText) tuples.
	type replacement struct {
		msgIdx     int
		contentIdx int
		text       string
	}
	var ops []replacement

	messages := gjson.GetBytes(body, "messages")
	if !messages.Exists() || !messages.IsArray() {
		return body, nil
	}

	seq := 0
	messages.ForEach(func(mi, msgVal gjson.Result) bool {
		content := msgVal.Get("content")
		if !content.IsArray() {
			return true
		}
		content.ForEach(func(ci, contentVal gjson.Result) bool {
			if contentVal.Get("type").String() != "image_url" {
				return true
			}
			if replacementText, ok := replacements[seq]; ok {
				ops = append(ops, replacement{
					msgIdx:     int(mi.Index),
					contentIdx: int(ci.Index),
					text:       replacementText,
				})
			}
			seq++
			return true
		})
		return true
	})

	// Apply replacements from highest to lowest index so earlier ops don't
	// invalidate the paths for later ops.
	for i := len(ops) - 1; i >= 0; i-- {
		op := ops[i]
		basePath := fmt.Sprintf("messages.%d.content.%d", op.msgIdx, op.contentIdx)

		var err error
		// Replace the entire content block: change type to "text", add "text" field,
		// delete "image_url" field.
		result, err = sjson.SetBytes(result, basePath+".type", "text")
		if err != nil {
			return body, fmt.Errorf("sjson set type failed: %w", err)
		}
		result, err = sjson.SetBytes(result, basePath+".text", op.text)
		if err != nil {
			return body, fmt.Errorf("sjson set text failed: %w", err)
		}
		result, err = sjson.DeleteBytes(result, basePath+".image_url")
		if err != nil {
			return body, fmt.Errorf("sjson delete image_url failed: %w", err)
		}
	}

	return result, nil
}
