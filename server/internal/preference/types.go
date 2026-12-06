package preference

import (
	"context"
	"time"
)

const (
	KindAddress  = "address"
	KindLanguage = "language"

	StatusPending   = "pending"
	StatusConfirmed = "confirmed"
)

// Preference 表示用户的单条使用偏好（待确认或已确认生效）。
type Preference struct {
	ID          string  `json:"id"`
	Kind        string  `json:"kind"`
	Value       string  `json:"value"`
	Status      string  `json:"status"`
	SourceText  *string `json:"source_text,omitempty"`
	CreatedAt   string  `json:"created_at"`
	ConfirmedAt *string `json:"confirmed_at,omitempty"`
	UpdatedAt   string  `json:"updated_at"`
}

// CreateInput 为主动记录待确认偏好候选的请求参数。
type CreateInput struct {
	Kind       string `json:"kind"`
	Value      string `json:"value"`
	SourceText string `json:"source_text,omitempty"`
}

// Candidate 表示从用户消息中识别出的可复用偏好候选。
type Candidate struct {
	Kind  string
	Value string
}

type storedPreference struct {
	ID          string
	OwnerID     string
	Kind        string
	Value       string
	Status      string
	SourceText  *string
	CreatedAt   time.Time
	ConfirmedAt *time.Time
	UpdatedAt   time.Time
}

// Store 抽象用户使用偏好的持久化存储（MemoryStore 与 PGStore）。
type Store interface {
	Propose(ctx context.Context, ownerID, kind, value, sourceText string) (Preference, error)
	List(ctx context.Context, ownerID string) ([]Preference, error)
	Confirm(ctx context.Context, ownerID, id string) (Preference, error)
	Delete(ctx context.Context, ownerID, id string) error
	ListConfirmed(ctx context.Context, ownerID string) ([]Preference, error)
}
