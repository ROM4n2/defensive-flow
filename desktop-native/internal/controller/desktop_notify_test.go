package controller

import "testing"

func TestNotificationCoordinatorBaselineFocusAndSettle(t *testing.T) {
	nc := NewNotificationCoordinator()
	nc.MarkBaseline([]string{"perm:s1:old"})

	if nc.ShouldNotify(NotifyEvent{ID: "perm:s1:old", Kind: NotifyPermission, SessionID: "s1", LaneID: "main"}, false, "s2", "main") {
		t.Fatal("baseline permission must not notify")
	}
	// 窗口已聚焦且正停留在同一会话和泳道 -> 静默。
	if nc.ShouldNotify(NotifyEvent{ID: "perm:s1:focused", Kind: NotifyPermission, SessionID: "s1", LaneID: "main"}, true, "s1", "main") {
		t.Fatal("focused matching lane must suppress notification")
	}
	// 窗口未聚焦 -> 允许弹通知；重复 ID 不重弹。
	if !nc.ShouldNotify(NotifyEvent{ID: "perm:s1:new", Kind: NotifyPermission, SessionID: "s1", LaneID: "main"}, false, "s1", "main") {
		t.Fatal("unfocused new permission should notify")
	}
	if nc.ShouldNotify(NotifyEvent{ID: "perm:s1:new", Kind: NotifyPermission, SessionID: "s1", LaneID: "main"}, false, "s1", "main") {
		t.Fatal("duplicate active notification must be suppressed")
	}
	// 已处理 -> 返回待撤回 ID 并清除。
	dismissed := nc.SettleActive("perm:s1:", nil)
	if len(dismissed) != 1 || dismissed[0] != "perm:s1:new" {
		t.Fatalf("expected perm:s1:new dismissed, got %+v", dismissed)
	}
	if st, flash := ComputeTaskbar(true, true, false); st != "paused" || !flash {
		t.Fatalf("expected paused+flash, got state=%q flash=%v", st, flash)
	}
	if st, flash := ComputeTaskbar(true, false, false); st != "indeterminate" || flash {
		t.Fatalf("expected indeterminate+no-flash, got state=%q flash=%v", st, flash)
	}
	if st, flash := ComputeTaskbar(false, false, true); st != "none" || flash {
		t.Fatalf("expected none+no-flash, got state=%q flash=%v", st, flash)
	}
}
