package adminsvc

import (
	"context"

	"github.com/pipigendut/dating-backend/internal/entities"
	"github.com/pipigendut/dating-backend/internal/repository"
)

// Audit action names. Keep them stable: they are stored and filtered on.
const (
	ActionLogin                    = "auth.login"
	ActionUserBan                  = "user.ban"
	ActionUserUnban                = "user.unban"
	ActionUserDeviceSignOut        = "user.device_sign_out"
	ActionUserGrantSub             = "user.grant_subscription"
	ActionUserGrantItem            = "user.grant_consumable"
	ActionVerificationApprove      = "verification.approve"
	ActionVerificationReject       = "verification.reject"
	ActionVerificationSelfieDelete = "verification.selfie_delete"
	ActionReportDismiss            = "report.dismiss"
	ActionReportAction             = "report.action"
	ActionEventCreate              = "event.create"
	ActionEventUpdate              = "event.update"
	ActionEventStatus              = "event.status"
	ActionEventOrganizerAdd        = "event.organizer_add"
	ActionEventOrganizerRemove     = "event.organizer_remove"
	ActionEventParticipantRemove   = "event.participant_remove"
	ActionEventCommentDelete       = "event.comment_delete"
	ActionMediaDelete              = "media.delete"
	ActionConfigUpdate             = "config.update"
	ActionConfigReload             = "config.reload"
	ActionConfigReset              = "config.reset"
	ActionConfigEmailTest          = "config.email_test"
	ActionPlanSave                 = "plan.save"
	ActionProductSave              = "product.save"
	ActionProductDelete            = "product.delete"
	ActionPaymentProviderUpdate    = "payment_provider.update"
	ActionPaymentMethodUpdate      = "payment_method.update"
	ActionPromotionCreate          = "promotion.create"
	ActionPromotionUpdate          = "promotion.update"
	ActionPromotionCodesCreate     = "promotion.codes_create"
	ActionPromotionCodeUpdate      = "promotion.code_update"
	ActionAnnouncementCreate       = "announcement.create"
	ActionAnnouncementUpdate       = "announcement.update"
	ActionAnnouncementDelete       = "announcement.delete"
	ActionAdminCreate              = "admin.create"
	ActionAdminUpdate              = "admin.update"
	ActionAdminResetPassword       = "admin.reset_password"
	ActionSessionRevoke            = "admin.revoke_session"
	ActionSessionRevokeAll         = "admin.revoke_all_sessions"
	ActionTwoFactorEnable          = "admin.2fa_enable"
	ActionTwoFactorReset           = "admin.2fa_reset"
	ActionRecoveryCodesNew         = "admin.2fa_recovery_codes"
	ActionRoleSave                 = "role.save"
	ActionRoleDelete               = "role.delete"
)

// Auditor writes the audit log.
type Auditor struct {
	repo repository.AuditRepository
}

func NewAuditor(repo repository.AuditRepository) *Auditor {
	return &Auditor{repo: repo}
}

// Record logs an action. A failure to write the log is reported but does not
// undo the action, which has already happened.
func (a *Auditor) Record(ctx context.Context, actor Actor, action, targetType, targetID string, details map[string]any) {
	entry := &entities.AdminAuditLog{
		AdminID:    actor.adminID(),
		Action:     action,
		TargetType: targetType,
		TargetID:   targetID,
		Details:    details,
		IP:         actor.IP,
	}
	if err := a.repo.Create(ctx, entry); err != nil {
		logger.ErrorContext(ctx, "audit not recorded", "action", action, "target_type", targetType, "target_id", targetID, "error", err)
	}
}

// List returns audit entries, newest first.
func (a *Auditor) List(ctx context.Context, filter repository.AuditFilter) ([]entities.AdminAuditLog, int64, error) {
	return a.repo.List(ctx, filter)
}
