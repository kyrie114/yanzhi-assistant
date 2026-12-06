package preference

import (
	"context"
	"fmt"
	"strings"

	"yanzhi/server/internal/apperr"
	"yanzhi/server/internal/platform/clock"
)

// Service 管理用户使用偏好的提出、确认、列出、删除以及已确认偏好注入。
type Service struct {
	store Store
}

func NewService(store Store) *Service {
	return &Service{store: store}
}

func formatPreference(rec storedPreference) Preference {
	out := Preference{
		ID:         rec.ID,
		Kind:       rec.Kind,
		Value:      rec.Value,
		Status:     rec.Status,
		SourceText: rec.SourceText,
		CreatedAt:  clock.Format(rec.CreatedAt),
		UpdatedAt:  clock.Format(rec.UpdatedAt),
	}
	if rec.ConfirmedAt != nil {
		formatted := clock.Format(*rec.ConfirmedAt)
		out.ConfirmedAt = &formatted
	}
	return out
}

// CreateCandidate 校验输入并保存一条待确认偏好（未点击确认前不生效）。
func (s *Service) CreateCandidate(ctx context.Context, ownerID string, in CreateInput) (Preference, error) {
	kind := strings.ToLower(strings.TrimSpace(in.Kind))
	if kind != KindAddress && kind != KindLanguage {
		return Preference{}, apperr.WithDetails("VALIDATION_ERROR", "偏好类型仅支持 address 或 language", map[string]any{"field": "kind"})
	}
	value := strings.TrimSpace(in.Value)
	if rs := []rune(value); len(rs) == 0 || len(rs) > 80 {
		return Preference{}, apperr.WithDetails("VALIDATION_ERROR", "偏好内容需要 1 到 80 个字符", map[string]any{"field": "value"})
	}
	sourceText := strings.TrimSpace(in.SourceText)
	if rs := []rune(sourceText); len(rs) > 200 {
		sourceText = string(rs[:200])
	}
	return s.store.Propose(ctx, ownerID, kind, value, sourceText)
}

// ProposeFromText 识别文本中的可复用称呼/语言偏好并记录为待确认状态。
func (s *Service) ProposeFromText(ctx context.Context, ownerID, text string) error {
	candidates := DetectCandidates(text)
	if len(candidates) == 0 {
		return nil
	}
	sourceText := strings.TrimSpace(text)
	if rs := []rune(sourceText); len(rs) > 200 {
		sourceText = string(rs[:200])
	}
	for _, c := range candidates {
		if _, err := s.store.Propose(ctx, ownerID, c.Kind, c.Value, sourceText); err != nil {
			return err
		}
	}
	return nil
}

// List 返回用户自己的全部待确认与已确认偏好。
func (s *Service) List(ctx context.Context, ownerID string) ([]Preference, error) {
	return s.store.List(ctx, ownerID)
}

// Confirm 确认一条待确认偏好使其在后续问答会话中生效；非所有者返回 ErrNotFound。
func (s *Service) Confirm(ctx context.Context, ownerID, id string) (Preference, error) {
	return s.store.Confirm(ctx, ownerID, id)
}

// Delete 删除用户的一条偏好；删除后后续会话不再使用。
func (s *Service) Delete(ctx context.Context, ownerID, id string) error {
	return s.store.Delete(ctx, ownerID, id)
}

// LoadConfirmed 实现 qa.PreferenceReader，仅读取当前用户已确认（confirmed）的偏好文本。
func (s *Service) LoadConfirmed(ctx context.Context, owner string) (string, error) {
	items, err := s.store.ListConfirmed(ctx, owner)
	if err != nil || len(items) == 0 {
		return "", err
	}
	var lines []string
	for _, item := range items {
		switch item.Kind {
		case KindAddress:
			lines = append(lines, fmt.Sprintf("- 称呼方式：%s", item.Value))
		case KindLanguage:
			lines = append(lines, fmt.Sprintf("- 回答语言：%s", item.Value))
		}
	}
	return strings.Join(lines, "\n"), nil
}
