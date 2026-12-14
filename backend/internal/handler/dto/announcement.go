package dto

import (
	"time"

	"github.com/Wei-Shaw/sub2api/internal/domain"
	"github.com/Wei-Shaw/sub2api/internal/service"
)

type Announcement struct {
	ID          int64                   `json:"id"`
	Title       string                  `json:"title"`
	Content     string                  `json:"content"`
	I18n        domain.AnnouncementI18n `json:"i18n,omitempty"`
	Status      string                  `json:"status"`
	NotifyMode  string                  `json:"notify_mode"`
	DisplayMode string                  `json:"display_mode"`

	Targeting service.AnnouncementTargeting `json:"targeting"`

	StartsAt *time.Time `json:"starts_at,omitempty"`
	EndsAt   *time.Time `json:"ends_at,omitempty"`

	CreatedBy *int64 `json:"created_by,omitempty"`
	UpdatedBy *int64 `json:"updated_by,omitempty"`

	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

type UserAnnouncement struct {
	ID          int64  `json:"id"`
	Title       string `json:"title"`
	Content     string `json:"content"`
	NotifyMode  string `json:"notify_mode"`
	DisplayMode string `json:"display_mode"`

	StartsAt *time.Time `json:"starts_at,omitempty"`
	EndsAt   *time.Time `json:"ends_at,omitempty"`

	ReadAt *time.Time `json:"read_at,omitempty"`

	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

func AnnouncementFromService(a *service.Announcement) *Announcement {
	if a == nil {
		return nil
	}
	return &Announcement{
		ID:          a.ID,
		Title:       a.Title,
		Content:     a.Content,
		I18n:        a.I18n,
		Status:      a.Status,
		NotifyMode:  a.NotifyMode,
		DisplayMode: normalizedAnnouncementDisplayMode(a.DisplayMode),
		Targeting:   a.Targeting,
		StartsAt:    a.StartsAt,
		EndsAt:      a.EndsAt,
		CreatedBy:   a.CreatedBy,
		UpdatedBy:   a.UpdatedBy,
		CreatedAt:   a.CreatedAt,
		UpdatedAt:   a.UpdatedAt,
	}
}

func UserAnnouncementFromService(a *service.UserAnnouncement) *UserAnnouncement {
	return UserAnnouncementFromServiceForLocale(a, "")
}

// UserAnnouncementFromServiceForLocale 按 Accept-Language 返回本地化后的用户公告（不对外输出 i18n 原始表）。
func UserAnnouncementFromServiceForLocale(a *service.UserAnnouncement, acceptLanguage string) *UserAnnouncement {
	if a == nil {
		return nil
	}
	title, content := a.Announcement.I18n.Localize(acceptLanguage, a.Announcement.Title, a.Announcement.Content)
	return &UserAnnouncement{
		ID:          a.Announcement.ID,
		Title:       title,
		Content:     content,
		NotifyMode:  a.Announcement.NotifyMode,
		DisplayMode: normalizedAnnouncementDisplayMode(a.Announcement.DisplayMode),
		StartsAt:    a.Announcement.StartsAt,
		EndsAt:      a.Announcement.EndsAt,
		ReadAt:      a.ReadAt,
		CreatedAt:   a.Announcement.CreatedAt,
		UpdatedAt:   a.Announcement.UpdatedAt,
	}
}

func normalizedAnnouncementDisplayMode(value string) string {
	if value == "notice" {
		return "notice"
	}
	return "timeline"
}

type AnnouncementCenterSummary struct {
	NoticeCount         int                `json:"notice_count"`
	TimelineCount       int                `json:"timeline_count"`
	TimelineUnreadCount int                `json:"timeline_unread_count"`
	Snapshot            string             `json:"snapshot"`
	PopupCandidates     []UserAnnouncement `json:"popup_candidates"`
}

func AnnouncementCenterSummaryFromService(summary *service.AnnouncementCenterSummary) *AnnouncementCenterSummary {
	return AnnouncementCenterSummaryFromServiceForLocale(summary, "")
}

// AnnouncementCenterSummaryFromServiceForLocale 返回按 Accept-Language 本地化的公告中心弹窗摘要。
func AnnouncementCenterSummaryFromServiceForLocale(summary *service.AnnouncementCenterSummary, acceptLanguage string) *AnnouncementCenterSummary {
	if summary == nil {
		return nil
	}
	popups := make([]UserAnnouncement, 0, len(summary.PopupCandidates))
	for i := range summary.PopupCandidates {
		popups = append(popups, *UserAnnouncementFromServiceForLocale(&summary.PopupCandidates[i], acceptLanguage))
	}
	return &AnnouncementCenterSummary{NoticeCount: summary.NoticeCount, TimelineCount: summary.TimelineCount, TimelineUnreadCount: summary.TimelineUnreadCount, Snapshot: summary.Snapshot, PopupCandidates: popups}
}
