package store

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestRetentionCleanupAndPersistence(t *testing.T) {
	tmp := t.TempDir()
	dbPath := filepath.Join(tmp, "test.db")
	filesDir := filepath.Join(tmp, "files")

	st, err := Open(dbPath, filesDir)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer st.Close()

	u1, err := st.CreateUser("alice", "hash1", "Alice", "superadmin")
	if err != nil {
		t.Fatalf("create u1: %v", err)
	}
	u2, err := st.CreateUser("bob", "hash2", "Bob", "user")
	if err != nil {
		t.Fatalf("create u2: %v", err)
	}
	if err := st.AddMutualFriends(u1.ID, u2.ID); err != nil {
		t.Fatalf("add friends: %v", err)
	}
	g, err := st.CreateGroup("1234567", "测试群", "desc", "INV12345", u1.ID, 1024*1024*100, 7)
	if err != nil {
		t.Fatalf("create group: %v", err)
	}
	if err := st.AddGroupMember(g.ID, u2.ID, "member"); err != nil {
		t.Fatalf("add group member: %v", err)
	}

	// 1. Messages stored with 24h TTL + idempotency
	m1, dup, err := st.CreateMessage("cid_1", "group", g.ID, u1.ID, "user", nil, "text", "hello 24h", "{}", nil, 24*3600)
	if err != nil || dup {
		t.Fatalf("create m1 failed: err=%v dup=%v", err, dup)
	}
	if got := m1.ExpiresAt - m1.CreatedAt; got != 24*3600 {
		t.Fatalf("expected 24h ttl, got %ds", got)
	}
	m1Dup, dup, err := st.CreateMessage("cid_1", "group", g.ID, u1.ID, "user", nil, "text", "hello 24h", "{}", nil, 24*3600)
	if err != nil || !dup || m1Dup.ID != m1.ID {
		t.Fatalf("expected duplicate idempotency hit, got err=%v dup=%v id=%d", err, dup, m1Dup.ID)
	}

	// 2. Insert an already-expired message and verify ListMessages hides it and CleanupExpired deletes it
	mExp, _, err := st.CreateMessage("cid_exp", "dm", u2.ID, u1.ID, "user", nil, "text", "old secret", "{}", nil, -10)
	if err != nil {
		t.Fatalf("create expired msg: %v", err)
	}
	dmList, err := st.ListMessages(u2.ID, "dm", u1.ID, 0, 50)
	if err != nil || len(dmList) != 0 {
		t.Fatalf("expected expired dm hidden, got len=%d err=%v", len(dmList), err)
	}

	// 3. Create 3 files: expired group_file, pinned expired group_file, active 7d group_file
	now := time.Now().Unix()
	makeFile := func(id, scope string, pinned bool, exp int64) string {
		storage := id + ".txt"
		full := filepath.Join(filesDir, storage)
		if err := os.WriteFile(full, []byte("hello-"+id), 0o644); err != nil {
			t.Fatalf("write file: %v", err)
		}
		e := exp
		err := st.InsertFile(&FileRecord{
			ID:          id,
			Scope:       scope,
			TargetType:  "group",
			TargetID:    g.ID,
			UploaderID:  u1.ID,
			Filename:    id + ".txt",
			MimeType:    "text/plain",
			SizeBytes:   int64(len("hello-" + id)),
			SHA256:      "abc",
			StorageName: storage,
			Folder:      "/",
			Pinned:      pinned,
			ExpiresAt:   &e,
			CreatedAt:   now,
		})
		if err != nil {
			t.Fatalf("insert file %s: %v", id, err)
		}
		return full
	}

	expGroupPath := makeFile("f_exp_group", "group_file", false, now-1)
	pinGroupPath := makeFile("f_pin_group", "group_file", true, now-1)
	keepGroupPath := makeFile("f_keep_group", "group_file", false, now+7*86400)
	expMediaPath := makeFile("f_exp_media", "chat_media", false, now-1)

	res, err := st.CleanupExpired()
	if err != nil {
		t.Fatalf("cleanup: %v", err)
	}
	if res.DeletedMessages != 1 {
		t.Fatalf("expected 1 deleted msg, got %d", res.DeletedMessages)
	}
	if res.DeletedFiles != 2 {
		t.Fatalf("expected 2 deleted files, got %d", res.DeletedFiles)
	}

	// Verify physically removed from disk & DB
	if _, err := st.GetMessageByID(mExp.ID); err != ErrNotFound {
		t.Fatalf("expected expired msg deleted from DB")
	}
	if _, err := st.GetMessageByID(m1.ID); err != nil {
		t.Fatalf("expected active msg preserved: %v", err)
	}
	if _, err := os.Stat(expGroupPath); !os.IsNotExist(err) {
		t.Fatalf("expected expired group file removed from disk")
	}
	if _, err := os.Stat(expMediaPath); !os.IsNotExist(err) {
		t.Fatalf("expected expired chat media removed from disk")
	}
	if _, err := os.Stat(pinGroupPath); err != nil {
		t.Fatalf("expected pinned group file kept on disk")
	}
	if _, err := os.Stat(keepGroupPath); err != nil {
		t.Fatalf("expected 7d active group file kept on disk")
	}

	// 4. Orphan unreferenced file older than 2 hours is automatically cleaned on next CleanupExpired
	orphanPath := filepath.Join(filesDir, "orphan_interrupted.bin")
	if err := os.WriteFile(orphanPath, []byte("orphan-bytes"), 0o644); err != nil {
		t.Fatalf("write orphan: %v", err)
	}
	oldMod := time.Now().Add(-3 * time.Hour)
	_ = os.Chtimes(orphanPath, oldMod, oldMod)
	res2, err := st.CleanupExpired()
	if err != nil {
		t.Fatalf("cleanup orphan: %v", err)
	}
	if res2.DeletedFiles != 1 {
		t.Fatalf("expected 1 orphan file cleaned, got %d", res2.DeletedFiles)
	}
	if _, err := os.Stat(orphanPath); !os.IsNotExist(err) {
		t.Fatalf("expected orphan file deleted from disk")
	}
}

func TestListConversationsAndSearchBatchCorrectness(t *testing.T) {
	tmp := t.TempDir()
	st, err := Open(filepath.Join(tmp, "batch.db"), filepath.Join(tmp, "files"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer st.Close()

	u1, _ := st.CreateUser("batch_a", "h1", "Alice", "superadmin")
	u2, _ := st.CreateUser("batch_b", "h2", "Bob", "user")
	u3, _ := st.CreateUser("batch_c", "h3", "Carol", "user")
	_ = st.AddMutualFriends(u1.ID, u2.ID)
	_ = st.AddMutualFriends(u1.ID, u3.ID)

	g1, _ := st.CreateGroup("7000001", "群一", "d1", "INV00001", u1.ID, 100<<20, 7)
	g2, _ := st.CreateGroup("7000002", "群二", "d2", "INV00002", u1.ID, 100<<20, 7)
	_ = st.AddGroupMember(g1.ID, u2.ID, "member")
	_ = st.AddGroupMember(g2.ID, u3.ID, "member")

	// Group 1: 2 messages from Bob -> Alice has 2 unread
	gm1, _, _ := st.CreateMessage("g1_1", "group", g1.ID, u2.ID, "user", nil, "text", "alpha needle 1", "{}", nil, 3600)
	gm2, _, _ := st.CreateMessage("g1_2", "group", g1.ID, u2.ID, "user", nil, "text", "alpha needle 2", "{}", nil, 3600)
	// Group 2: 1 message from Alice herself -> Alice has 0 unread
	_, _, _ = st.CreateMessage("g2_1", "group", g2.ID, u1.ID, "user", nil, "text", "self msg", "{}", nil, 3600)
	// DM u2 -> u1 (unread), and u1 -> u2 (peer read receipt)
	dm1, _, _ := st.CreateMessage("dm_1", "dm", u2.ID, u1.ID, "user", nil, "text", "hi bob", "{}", nil, 3600)
	dm2, _, _ := st.CreateMessage("dm_2", "dm", u1.ID, u2.ID, "user", nil, "text", "hi alice needle", "{}", nil, 3600)
	// Expired DM from u3 -> u1 must not appear as last message or unread
	_, _, _ = st.CreateMessage("dm_exp", "dm", u1.ID, u3.ID, "user", nil, "text", "expired", "{}", nil, -30)

	_ = st.MarkRead(u2.ID, "dm", u1.ID, dm1.ID)
	pinned := true
	_ = st.SetConversationMeta(u1.ID, "group", g1.ID, &pinned, nil, nil)

	convs, err := st.ListConversations(u1.ID)
	if err != nil {
		t.Fatalf("ListConversations: %v", err)
	}
	byKey := map[string]ConversationSummary{}
	for _, c := range convs {
		byKey[c.TargetType+":"+c.Title] = c
	}
	cg1 := byKey["group:群一"]
	if !cg1.Pinned || cg1.UnreadCount != 2 || cg1.LastMessage == nil || cg1.LastMessage.ID != gm2.ID {
		t.Fatalf("unexpected group 1 summary: %+v (last=%+v)", cg1, cg1.LastMessage)
	}
	cg2 := byKey["group:群二"]
	if cg2.UnreadCount != 0 || cg2.LastMessage == nil {
		t.Fatalf("unexpected group 2 summary: %+v", cg2)
	}
	cdm2 := byKey["dm:Bob"]
	if cdm2.UnreadCount != 1 || cdm2.PeerReadID != dm1.ID || cdm2.LastMessage == nil || cdm2.LastMessage.ID != dm2.ID {
		t.Fatalf("unexpected dm Bob summary: %+v (last=%+v)", cdm2, cdm2.LastMessage)
	}
	cdm3 := byKey["dm:Carol"]
	if cdm3.UnreadCount != 0 || cdm3.LastMessage != nil {
		t.Fatalf("expected expired DM Carol empty, got %+v", cdm3)
	}

	// Mark group 1 read up to gm1 -> unread drops to 1; up to gm2 -> unread drops to 0
	_ = st.MarkRead(u1.ID, "group", g1.ID, gm1.ID)
	convs2, _ := st.ListConversations(u1.ID)
	for _, c := range convs2 {
		if c.TargetType == "group" && c.TargetID == g1.ID && c.UnreadCount != 1 {
			t.Fatalf("expected unread=1 after partial read, got %d", c.UnreadCount)
		}
	}
	_ = st.MarkRead(u1.ID, "group", g1.ID, gm2.ID)
	convs3, _ := st.ListConversations(u1.ID)
	for _, c := range convs3 {
		if c.TargetType == "group" && c.TargetID == g1.ID && c.UnreadCount != 0 {
			t.Fatalf("expected unread=0 after full read, got %d", c.UnreadCount)
		}
	}

	// Verify batched SearchMessages returns chronological order with enriched SenderName
	hits, err := st.SearchMessages(u1.ID, "group", g1.ID, "needle", 20)
	if err != nil || len(hits) != 2 || hits[0].ID != gm1.ID || hits[1].ID != gm2.ID || hits[0].SenderName != "Bob" {
		t.Fatalf("unexpected SearchMessages batch result: err=%v hits=%+v", err, hits)
	}

	// Verify recalled messages do not contribute to unread count
	gm3, _, _ := st.CreateMessage("g1_3", "group", g1.ID, u2.ID, "user", nil, "text", "recalled msg", "{}", nil, 3600)
	_, _ = st.RecallMessage(gm3.ID)
	convs4, _ := st.ListConversations(u1.ID)
	for _, c := range convs4 {
		if c.TargetType == "group" && c.TargetID == g1.ID && c.UnreadCount != 0 {
			t.Fatalf("expected unread=0 for recalled message, got %d", c.UnreadCount)
		}
	}
}

func TestCheckinOverviewReturnsMyStatsOutsideTop20AndFriendRequestAtomic(t *testing.T) {
	tmp := t.TempDir()
	st, err := Open(filepath.Join(tmp, "act.db"), filepath.Join(tmp, "files"))
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer st.Close()

	owner, err := st.CreateUser("ck_owner", "h", "Owner", "superadmin")
	if err != nil {
		t.Fatalf("create owner: %v", err)
	}
	g, err := st.CreateGroup("999001", "LargeGroup", "", "INV99901", owner.ID, 100<<20, 7)
	if err != nil {
		t.Fatalf("create group: %v", err)
	}

	// Create 22 users; give users 1..21 higher points than user 22 so user 22 ranks #22 (outside Top 20)
	var tailUser *User
	for i := 1; i <= 22; i++ {
		u, err := st.CreateUser("ck_u_"+string(rune('a'+i-1)), "h", "Member", "user")
		if err != nil {
			t.Fatalf("create user %d: %v", i, err)
		}
		_ = st.AddGroupMember(g.ID, u.ID, "member")
		if _, err := st.DoGroupCheckin(g.ID, u.ID, ""); err != nil {
			t.Fatalf("checkin user %d: %v", i, err)
		}
		if i <= 21 {
			if _, err := st.SetGroupMemberPoints(g.ID, u.ID, 500, "test seed", "admin", "user", owner.ID, owner.Nickname); err != nil {
				t.Fatalf("set points user %d: %v", i, err)
			}
		} else {
			tailUser = u
		}
	}

	ov, err := st.GetGroupCheckinOverview(g.ID, tailUser.ID)
	if err != nil {
		t.Fatalf("GetGroupCheckinOverview: %v", err)
	}
	if len(ov.Leaderboard) != 20 {
		t.Fatalf("expected leaderboard capped at 20, got %d", len(ov.Leaderboard))
	}
	if ov.MyStats == nil || ov.MyStats.UserID != tailUser.ID || ov.MyStats.TotalDays != 1 {
		t.Fatalf("expected MyStats populated for viewer outside Top 20, got %+v", ov.MyStats)
	}

	// Friend request atomic handling: rejecting after accepting must NOT overwrite accepted status
	fr, err := st.CreateFriendRequest(owner.ID, tailUser.ID, "hi")
	if err != nil {
		t.Fatalf("CreateFriendRequest: %v", err)
	}
	res1, err := st.HandleFriendRequest(fr.ID, tailUser.ID, true)
	if err != nil || res1.Status != "accepted" {
		t.Fatalf("expected accepted, got status=%v err=%v", res1, err)
	}
	res2, err := st.HandleFriendRequest(fr.ID, tailUser.ID, false)
	if err != nil || res2.Status != "accepted" {
		t.Fatalf("expected second handle to stay accepted atomically, got %+v err=%v", res2, err)
	}

	// TransferGroupOwner to a non-member MUST rollback and preserve original owner
	outsider, _ := st.CreateUser("ck_outsider", "h", "Outsider", "user")
	if err := st.TransferGroupOwner(g.ID, owner.ID, outsider.ID); err != ErrNotFound {
		t.Fatalf("expected ErrNotFound transferring owner to non-member, got %v", err)
	}
	grpAfter, err := st.GetGroupByID(g.ID)
	if err != nil || grpAfter.OwnerID != owner.ID {
		t.Fatalf("expected original owner %d preserved after failed transfer, got %+v", owner.ID, grpAfter)
	}
	ownerMem, err := st.GetGroupMember(g.ID, owner.ID)
	if err != nil || ownerMem.Role != "owner" {
		t.Fatalf("expected original owner role intact, got %+v err=%v", ownerMem, err)
	}
}
