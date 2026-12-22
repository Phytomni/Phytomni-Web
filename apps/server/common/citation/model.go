package citation

type Vertical string

const (
	VerticalSuperscript Vertical = "superscript"
	VerticalSubscript   Vertical = "subscript"
)

type Run struct {
	Text     string   `json:"text"`
	Bold     bool     `json:"bold,omitempty"`
	Italic   bool     `json:"italic,omitempty"`
	Vertical Vertical `json:"vertical,omitempty"`
}

type Link struct {
	Label string `json:"label"`
	Href  string `json:"href"`
}

type Presentation struct {
	Runs  []Run  `json:"runs"`
	Links []Link `json:"links"`
}

type Source struct {
	Title, AU, TI, SO, VL, BP, EP, AR, PY, DI, DL, PM, Formatted string
}

const (
	ClaimRelationSupports  = "supports"
	ClaimRelationConflicts = "conflicts"
	ClaimRelationRelated   = "related"
	ClaimRelationUnlocated = "unlocated"
)

// C3 v2 closed relation, delivery, and legacy-status constants.
const (
	C3RelationSupports    = "supports"
	C3RelationContradicts = "contradicts"
	C3RelationRelatedOnly = "related_only"
	C3RelationUnsupported = "unsupported"

	C3DeliveryInline      = "inline"
	C3DeliveryReference   = "reference"
	C3DeliveryUnavailable = "unavailable"

	C3StatusUnverified         = "unverified"
	C3ReasonLegacyNotCollected = "legacy_not_collected"
)

type ClaimEvidenceItem struct {
	ClaimID         string `json:"claim_id"`
	Text            string `json:"text"`
	DocID           string `json:"doc_id"`
	Version         string `json:"version,omitempty"`
	Locator         string `json:"locator"`
	Relation        string `json:"relation"`
	EvidenceExcerpt string `json:"evidence_excerpt,omitempty"`
	ExcerptRedacted bool   `json:"excerpt_redacted,omitempty"`
	RefIndex        *int   `json:"ref_index,omitempty"`
}
