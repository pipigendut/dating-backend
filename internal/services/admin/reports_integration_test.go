package adminsvc

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/pipigendut/dating-backend/internal/entities"
	"github.com/pipigendut/dating-backend/internal/rbac"
	"github.com/pipigendut/dating-backend/internal/repository"
	"github.com/pipigendut/dating-backend/internal/repository/impl"
	"github.com/pipigendut/dating-backend/internal/services"
)

// notified records whom the report service told their report was reviewed.
type notified struct{ calls [][]uuid.UUID }

func (n *notified) TriggerReportReviewedNotification(_ context.Context, ids []uuid.UUID) error {
	n.calls = append(n.calls, ids)
	return nil
}

func (f *fixture) reportService() *ReportService {
	svc, _ := f.reportServiceNotifying()
	return svc
}

func (f *fixture) reportServiceNotifying() (*ReportService, *notified) {
	auditor := NewAuditor(impl.NewAuditRepository(f.db))
	users := NewUserService(impl.NewBackofficeRepository(f.db), impl.NewCatalogRepository(f.db), impl.NewSessionRepo(f.db), impl.NewDeviceRepository(f.db), nil, auditor)
	n := &notified{}
	return NewReportService(impl.NewReportRepository(f.db), users, n, auditor), n
}

func (f *fixture) fileReport(by *entities.User, entityID uuid.UUID, reason entities.ReportReason) uuid.UUID {
	f.t.Helper()
	r := &entities.UserReport{ID: uuid.New(), ReporterUserID: by.ID, ReportedEntityID: entityID, Reason: reason, Status: entities.ReportStatusOpen}
	if err := f.db.Create(r).Error; err != nil {
		f.t.Fatal(err)
	}
	return r.ID
}

func (f *fixture) reportStatus(id uuid.UUID) entities.UserReport {
	f.t.Helper()
	var r entities.UserReport
	if err := f.db.First(&r, "id = ?", id).Error; err != nil {
		f.t.Fatal(err)
	}
	return r
}

func (f *fixture) auditCount(action, targetID string) int64 {
	f.t.Helper()
	var n int64
	f.db.Table("admin_audit_logs").Where("action = ? AND target_id = ?", action, targetID).Count(&n)
	return n
}

func TestReportQueueListsAndDismisses(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	svc := f.reportService()
	mod := f.actorFor(f.admin(f.role(false, rbac.ReportsView, rbac.ReportsManage)))

	alice, bob, carol, dave := f.appUser("Alice"), f.appUser("Bob"), f.appUser("Carol"), f.appUser("Dave")
	group := f.appGroup("Bob & Dave", bob, dave)
	onBob := f.fileReport(alice, bob.EntityID, entities.ReportReasonScam)
	f.fileReport(carol, bob.EntityID, entities.ReportReasonHarassment)
	onGroup := f.fileReport(alice, group.EntityID, entities.ReportReasonFakeProfile)

	// Reports about bob: on him and on the group he is in.
	items, total, err := svc.List(ctx, repository.ReportFilter{UserID: &bob.ID, Status: entities.ReportStatusOpen, Page: repository.Page{Number: 1, Size: 10}})
	if err != nil || total != 3 || len(items) != 3 {
		t.Fatalf("reports about bob = %d (total %d), %v; want 3", len(items), total, err)
	}
	for _, it := range items {
		switch it.ID {
		case onBob:
			if it.TargetType != "user" || it.TargetUserID == nil || *it.TargetUserID != bob.ID || it.TargetName != "Bob" || it.OpenOnTarget != 2 || it.ReporterName != "Alice" || it.ReporterTotal != 2 {
				t.Errorf("report on bob = %+v", it)
			}
		case onGroup:
			if it.TargetType != "group" || it.TargetUserID != nil || it.TargetName != "Bob & Dave" || it.OpenOnTarget != 1 {
				t.Errorf("report on the group = %+v", it)
			}
		}
	}
	// Carol is not the subject of any report.
	if _, total, _ := svc.List(ctx, repository.ReportFilter{UserID: &carol.ID}); total != 0 {
		t.Fatalf("reports about carol = %d, want 0", total)
	}
	if _, _, err := svc.List(ctx, repository.ReportFilter{Status: "closed"}); !errors.Is(err, ErrValidation) {
		t.Fatalf("unknown status: %v", err)
	}

	// The group report shows its members, to choose whom to act on.
	d, err := svc.Get(ctx, onGroup)
	if err != nil || len(d.Members) != 2 {
		t.Fatalf("group report detail: %d members, %v", len(d.Members), err)
	}

	if err := svc.Dismiss(ctx, mod, onBob, " not a scam "); err != nil {
		t.Fatal(err)
	}
	r := f.reportStatus(onBob)
	if r.Status != entities.ReportStatusDismissed || r.ResolvedAt == nil || r.ResolvedByAdminID == nil || r.ResolutionNote != "not a scam" {
		t.Fatalf("dismissed report = %+v", r)
	}
	if err := svc.Dismiss(ctx, mod, onBob, ""); !errors.Is(err, ErrConflict) {
		t.Fatalf("dismissing twice: %v, want conflict", err)
	}
	if err := svc.Dismiss(ctx, mod, uuid.New(), ""); !errors.Is(err, ErrNotFound) {
		t.Fatalf("dismissing a missing report: %v, want not found", err)
	}
	if n := f.auditCount(ActionReportDismiss, onBob.String()); n != 1 {
		t.Fatalf("dismiss audit entries = %d, want 1", n)
	}
	// Carol's report on bob is still open.
	if d, _ := svc.Get(ctx, onGroup); d.Status != entities.ReportStatusOpen {
		t.Fatal("dismissing one report touched another")
	}
}

func TestActingOnAReportBansAndClosesTheOthers(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	svc := f.reportService()
	reportsOnly := f.actorFor(f.admin(f.role(false, rbac.ReportsView, rbac.ReportsManage)))
	mod := f.actorFor(f.admin(f.role(false, rbac.ReportsView, rbac.ReportsManage, rbac.UsersManage)))

	alice, bob, carol, dave, erin := f.appUser("Alice"), f.appUser("Bob"), f.appUser("Carol"), f.appUser("Dave"), f.appUser("Erin")
	group := f.appGroup("Bob & Dave", bob, dave)
	first := f.fileReport(alice, bob.EntityID, entities.ReportReasonHarassment)
	second := f.fileReport(carol, bob.EntityID, entities.ReportReasonHarassment)
	onGroup := f.fileReport(erin, group.EntityID, entities.ReportReasonScam)
	onAlice := f.fileReport(carol, alice.EntityID, entities.ReportReasonScam)

	// Handling reports does not grant banning.
	if _, err := svc.Act(ctx, reportsOnly, first, ActInput{UserID: bob.ID, BanReason: "harassment"}); !errors.Is(err, ErrForbidden) {
		t.Fatalf("acting without users.manage: %v, want forbidden", err)
	}
	if _, err := svc.Act(ctx, mod, first, ActInput{UserID: bob.ID, BanReason: " "}); !errors.Is(err, ErrValidation) {
		t.Fatalf("acting without a ban reason: %v", err)
	}
	// Only the reported user can be banned through the report.
	if _, err := svc.Act(ctx, mod, first, ActInput{UserID: carol.ID, BanReason: "x"}); !errors.Is(err, ErrValidation) {
		t.Fatalf("banning someone else through a report: %v", err)
	}
	if u, _ := svc.users.Get(ctx, carol.ID); u.Status == entities.UserStatusBanned {
		t.Fatal("carol was banned")
	}

	closed, err := svc.Act(ctx, mod, first, ActInput{UserID: bob.ID, BanReason: "harassment", Note: "many reports"})
	if err != nil || closed != 2 {
		t.Fatalf("act: closed %d, %v; want both reports on bob closed", closed, err)
	}
	if u, _ := svc.users.Get(ctx, bob.ID); u.Status != entities.UserStatusBanned || u.BanReason != "harassment" {
		t.Fatalf("bob after the action = %s (%q)", u.Status, u.BanReason)
	}
	for _, id := range []uuid.UUID{first, second} {
		r := f.reportStatus(id)
		if r.Status != entities.ReportStatusActioned || r.ActionUserID == nil || *r.ActionUserID != bob.ID || r.ResolvedByAdminID == nil {
			t.Errorf("report %s = %+v, want actioned on bob", id, r)
		}
	}
	// Reports on other entities stay open, the group one included: banning
	// bob directly is not a decision about the group.
	for _, id := range []uuid.UUID{onGroup, onAlice} {
		if r := f.reportStatus(id); r.Status != entities.ReportStatusOpen {
			t.Errorf("report %s = %s, want open", id, r.Status)
		}
	}
	if _, err := svc.Act(ctx, mod, second, ActInput{UserID: bob.ID, BanReason: "again"}); !errors.Is(err, ErrConflict) {
		t.Fatalf("acting on a closed report: %v, want conflict", err)
	}
	if n := f.auditCount(ActionReportAction, first.String()); n != 1 {
		t.Fatalf("action audit entries = %d", n)
	}
	if n := f.auditCount(ActionUserBan, bob.ID.String()); n != 1 {
		t.Fatalf("ban audit entries = %d", n)
	}

	// A group report: ban the member the moderator picks.
	if _, err := svc.Act(ctx, mod, onGroup, ActInput{UserID: dave.ID, BanReason: "scam"}); err != nil {
		t.Fatal(err)
	}
	if u, _ := svc.users.Get(ctx, dave.ID); u.Status != entities.UserStatusBanned {
		t.Fatal("dave was not banned")
	}
	if r := f.reportStatus(onGroup); r.Status != entities.ReportStatusActioned || *r.ActionUserID != dave.ID {
		t.Fatalf("group report = %+v", r)
	}
}

// A report on a group outlives the group: it keeps the group's name and
// members from when it was filed, and a moderator can still act on them.
func TestReportOnAGroupSurvivesTheGroup(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	svc := f.reportService()
	mod := f.actorFor(f.admin(f.role(false, rbac.ReportsView, rbac.ReportsManage, rbac.UsersManage)))
	appReports := services.NewReportService(impl.NewReportRepository(f.db), impl.NewEntityRepository(f.db), nil)

	alice, bob, dave := f.appUser("Alice"), f.appUser("Bob"), f.appUser("Dave")
	group := f.appGroup("Bob & Dave", bob, dave)
	if err := appReports.Report(ctx, alice.ID, services.ReportInput{EntityID: group.EntityID, Reason: entities.ReportReasonHarassment, Details: "dave threatened me"}); err != nil {
		t.Fatal(err)
	}
	var filed entities.UserReport
	if err := f.db.First(&filed, "reported_entity_id = ?", group.EntityID).Error; err != nil {
		t.Fatal(err)
	}
	if filed.TargetType != "group" || filed.TargetName != "Bob & Dave" || len(filed.TargetUserIDs) != 2 {
		t.Fatalf("snapshot = %q %q %v", filed.TargetType, filed.TargetName, filed.TargetUserIDs)
	}

	// The owner disbands the group.
	if err := impl.NewGroupRepository(f.db).DisbandGroup(ctx, group.ID, group.EntityID); err != nil {
		t.Fatal(err)
	}

	d, err := svc.Get(ctx, filed.ID)
	if err != nil {
		t.Fatalf("the report did not survive the group: %v", err)
	}
	if !d.TargetDeleted || d.TargetName != "Bob & Dave" || d.TargetType != "group" || len(d.Members) != 2 {
		t.Fatalf("report after disbanding = deleted %v, %q %q, %d members", d.TargetDeleted, d.TargetType, d.TargetName, len(d.Members))
	}
	// It is still among the reports about dave.
	if _, total, _ := svc.List(ctx, repository.ReportFilter{UserID: &dave.ID}); total != 1 {
		t.Fatalf("reports about dave after the group is gone = %d, want 1", total)
	}
	// And the moderator can still ban the member responsible.
	if _, err := svc.Act(ctx, mod, filed.ID, ActInput{UserID: dave.ID, BanReason: "threats"}); err != nil {
		t.Fatal(err)
	}
	if u, _ := svc.users.Get(ctx, dave.ID); u.Status != entities.UserStatusBanned {
		t.Fatal("dave was not banned")
	}
	// Nobody else through it.
	if _, err := svc.Act(ctx, mod, filed.ID, ActInput{UserID: alice.ID, BanReason: "x"}); err == nil {
		t.Fatal("acted on a closed report")
	}
}

func TestReportersAreToldTheirReportWasReviewed(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	svc, n := f.reportServiceNotifying()
	mod := f.actorFor(f.admin(f.role(false, rbac.ReportsView, rbac.ReportsManage, rbac.UsersManage)))
	alice, bob, carol, dave := f.appUser("Alice"), f.appUser("Bob"), f.appUser("Carol"), f.appUser("Dave")

	// Dismissing one report tells its reporter.
	onDave := f.fileReport(alice, dave.EntityID, entities.ReportReasonFakeProfile)
	if err := svc.Dismiss(ctx, mod, onDave, ""); err != nil {
		t.Fatal(err)
	}
	if len(n.calls) != 1 || len(n.calls[0]) != 1 || n.calls[0][0] != alice.ID {
		t.Fatalf("after dismissing: notified %v, want [alice]", n.calls)
	}

	// Acting on one report closes all on bob and tells every reporter once.
	first := f.fileReport(alice, bob.EntityID, entities.ReportReasonHarassment)
	f.fileReport(carol, bob.EntityID, entities.ReportReasonScam)
	if _, err := svc.Act(ctx, mod, first, ActInput{UserID: bob.ID, BanReason: "harassment"}); err != nil {
		t.Fatal(err)
	}
	last := n.calls[len(n.calls)-1]
	got := map[uuid.UUID]bool{}
	for _, id := range last {
		got[id] = true
	}
	if len(n.calls) != 2 || len(last) != 2 || !got[alice.ID] || !got[carol.ID] {
		t.Fatalf("after acting: notified %v, want alice and carol once each", n.calls)
	}

	// A refused action (already closed) tells nobody.
	if err := svc.Dismiss(ctx, mod, onDave, ""); err == nil {
		t.Fatal("dismissed twice")
	}
	if len(n.calls) != 2 {
		t.Fatalf("a refused dismiss notified: %v", n.calls)
	}
}
