package qa

import (
	"bytes"
	"context"
	"encoding/csv"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"yanzhi/server/internal/apperr"
	"yanzhi/server/internal/platform/clock"
)

const (
	FeedbackRatingUp   = "up"
	FeedbackRatingDown = "down"

	FeedbackReasonWrongCitation = "wrong_citation"
	FeedbackReasonOffTopic      = "off_topic"
	FeedbackReasonIncomplete    = "incomplete"
	FeedbackReasonWrongRelation = "wrong_relation"
	FeedbackReasonOther         = "other"
)

// Feedback 表示对单轮回答的一条最新用户反馈。
type Feedback struct {
	TurnID    string `json:"turn_id"`
	Rating    string `json:"rating"`
	Reason    string `json:"reason,omitempty"`
	UpdatedAt string `json:"updated_at"`
}

// PutFeedbackInput 为写入或更新回答反馈的请求载荷。
type PutFeedbackInput struct {
	Rating string `json:"rating"`
	Reason string `json:"reason"`
}

// FeedbackReasonCounts 按点踩原因聚合每日数量。
type FeedbackReasonCounts struct {
	WrongCitation int `json:"wrong_citation"`
	OffTopic      int `json:"off_topic"`
	Incomplete    int `json:"incomplete"`
	WrongRelation int `json:"wrong_relation"`
	Other         int `json:"other"`
	Unspecified   int `json:"unspecified"`
}

// FeedbackDailySummary 为管理端按日导出的脱敏反馈统计（不含提问与回答正文）。
type FeedbackDailySummary struct {
	Date      string               `json:"date"`
	UpCount   int                  `json:"up_count"`
	DownCount int                  `json:"down_count"`
	Total     int                  `json:"total"`
	Reasons   FeedbackReasonCounts `json:"reasons"`
}

// FeedbackExportQuery 定义管理端导出按日反馈汇总的闭区间时间窗。
type FeedbackExportQuery struct {
	From *time.Time
	To   *time.Time
}

type feedbackDailyRecord struct {
	Rating    string
	Reason    string
	UpdatedAt time.Time
}

// NormalizeFeedbackInput 校验并规范化反馈评分与点踩原因；切换为点赞时自动清空原因。
func NormalizeFeedbackInput(rawRating, rawReason string) (rating, reason string, err error) {
	rating = strings.ToLower(strings.TrimSpace(rawRating))
	reason = strings.ToLower(strings.TrimSpace(rawReason))

	switch rating {
	case FeedbackRatingUp:
		return FeedbackRatingUp, "", nil
	case FeedbackRatingDown:
		switch reason {
		case "",
			FeedbackReasonWrongCitation,
			FeedbackReasonOffTopic,
			FeedbackReasonIncomplete,
			FeedbackReasonWrongRelation,
			FeedbackReasonOther:
			return FeedbackRatingDown, reason, nil
		default:
			return "", "", apperr.WithDetails("VALIDATION_ERROR", "不支持的点踩原因", map[string]any{"field": "reason"})
		}
	default:
		return "", "", apperr.WithDetails("VALIDATION_ERROR", "反馈类型仅支持 up 或 down", map[string]any{"field": "rating"})
	}
}

// ParseFeedbackExportQuery 解析导出接口的起止时间（支持 YYYY-MM-DD 或 RFC3339）。
func ParseFeedbackExportQuery(rawFrom, rawTo string) (FeedbackExportQuery, error) {
	var q FeedbackExportQuery
	if s := strings.TrimSpace(rawFrom); s != "" {
		tm, err := parseFeedbackTimeBound(s, false)
		if err != nil {
			return FeedbackExportQuery{}, apperr.WithDetails("VALIDATION_ERROR", "起始时间格式不正确", map[string]any{"field": "from"})
		}
		q.From = &tm
	}
	if s := strings.TrimSpace(rawTo); s != "" {
		tm, err := parseFeedbackTimeBound(s, true)
		if err != nil {
			return FeedbackExportQuery{}, apperr.WithDetails("VALIDATION_ERROR", "结束时间格式不正确", map[string]any{"field": "to"})
		}
		q.To = &tm
	}
	if q.From != nil && q.To != nil && q.From.After(*q.To) {
		return FeedbackExportQuery{}, apperr.WithDetails("VALIDATION_ERROR", "起始时间不能晚于结束时间", map[string]any{"field": "from"})
	}
	return q, nil
}

func parseFeedbackTimeBound(raw string, endOfDay bool) (time.Time, error) {
	if tm, err := time.Parse(time.RFC3339Nano, raw); err == nil {
		return tm.UTC(), nil
	}
	if tm, err := time.Parse(time.RFC3339, raw); err == nil {
		return tm.UTC(), nil
	}
	if tm, err := time.ParseInLocation("2006-01-02", raw, clock.Shanghai); err == nil {
		if endOfDay {
			tm = tm.Add(24*time.Hour - time.Nanosecond)
		}
		return tm.UTC(), nil
	}
	return time.Time{}, fmt.Errorf("invalid time %q", raw)
}

func aggregateFeedbackDaily(records []feedbackDailyRecord) []FeedbackDailySummary {
	byDay := make(map[string]*FeedbackDailySummary)
	for _, rec := range records {
		day := rec.UpdatedAt.In(clock.Shanghai).Format("2006-01-02")
		item, ok := byDay[day]
		if !ok {
			item = &FeedbackDailySummary{Date: day}
			byDay[day] = item
		}
		item.Total++
		if rec.Rating == FeedbackRatingUp {
			item.UpCount++
			continue
		}
		if rec.Rating == FeedbackRatingDown {
			item.DownCount++
			switch rec.Reason {
			case FeedbackReasonWrongCitation:
				item.Reasons.WrongCitation++
			case FeedbackReasonOffTopic:
				item.Reasons.OffTopic++
			case FeedbackReasonIncomplete:
				item.Reasons.Incomplete++
			case FeedbackReasonWrongRelation:
				item.Reasons.WrongRelation++
			case FeedbackReasonOther:
				item.Reasons.Other++
			default:
				item.Reasons.Unspecified++
			}
		}
	}
	out := make([]FeedbackDailySummary, 0, len(byDay))
	for _, item := range byDay {
		out = append(out, *item)
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].Date > out[j].Date
	})
	return out
}

// FormatFeedbackCSV 将每日反馈汇总渲染为不含任何问答正文的 CSV 字节流。
func FormatFeedbackCSV(items []FeedbackDailySummary) ([]byte, error) {
	var buf bytes.Buffer
	w := csv.NewWriter(&buf)
	if err := w.Write([]string{
		"date",
		"total",
		"up_count",
		"down_count",
		"wrong_citation",
		"off_topic",
		"incomplete",
		"wrong_relation",
		"other",
		"unspecified",
	}); err != nil {
		return nil, err
	}
	for _, item := range items {
		if err := w.Write([]string{
			item.Date,
			strconv.Itoa(item.Total),
			strconv.Itoa(item.UpCount),
			strconv.Itoa(item.DownCount),
			strconv.Itoa(item.Reasons.WrongCitation),
			strconv.Itoa(item.Reasons.OffTopic),
			strconv.Itoa(item.Reasons.Incomplete),
			strconv.Itoa(item.Reasons.WrongRelation),
			strconv.Itoa(item.Reasons.Other),
			strconv.Itoa(item.Reasons.Unspecified),
		}); err != nil {
			return nil, err
		}
	}
	w.Flush()
	if err := w.Error(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// PutTurnFeedback 仅允许会话所有者为所属轮次保存或覆盖一条最新反馈。
func (s *Service) PutTurnFeedback(ctx context.Context, owner, turnID string, in PutFeedbackInput) (Feedback, error) {
	rating, reason, err := NormalizeFeedbackInput(in.Rating, in.Reason)
	if err != nil {
		return Feedback{}, err
	}
	return s.store.PutFeedback(ctx, owner, turnID, rating, reason)
}

// ExportDailyFeedbackSummary 导出按北京自然日聚合的反馈汇总（不含提问与回答内容）。
func (s *Service) ExportDailyFeedbackSummary(ctx context.Context, q FeedbackExportQuery) ([]FeedbackDailySummary, error) {
	return s.store.ExportDailyFeedbackSummary(ctx, q.From, q.To)
}
