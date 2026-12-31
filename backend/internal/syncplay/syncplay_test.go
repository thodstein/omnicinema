package syncplay

import (
	"encoding/json"
	"errors"
	"math"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"
)

type fakeClock struct {
	mu sync.Mutex
	t  time.Time
}

func newFakeClock(t time.Time) *fakeClock { return &fakeClock{t: t} }

func (c *fakeClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}

func (c *fakeClock) Advance(d time.Duration) {
	c.mu.Lock()
	c.t = c.t.Add(d)
	c.mu.Unlock()
}

// seqReader is a deterministic pseudo-random byte stream for tests.
type seqReader struct {
	mu    sync.Mutex
	state uint64
}

func newSeqReader(seed uint64) *seqReader {
	if seed == 0 {
		seed = 0x9E3779B97F4A7C15
	}
	return &seqReader{state: seed}
}

func (r *seqReader) Read(p []byte) (int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for i := range p {
		x := r.state
		x ^= x << 13
		x ^= x >> 7
		x ^= x << 17
		r.state = x
		p[i] = byte(x >> 24)
	}
	return len(p), nil
}

var testEpoch = time.Date(2027, 1, 1, 12, 0, 0, 0, time.UTC)

func newTestService(clk *fakeClock, maxRooms int) *Service {
	return New(Options{
		Now:      clk.Now,
		Rand:     newSeqReader(42),
		MaxRooms: maxRooms,
	})
}

func isAllowedRoomID(id string) bool {
	if len(id) != roomIDLength {
		return false
	}
	for _, c := range id {
		if !strings.ContainsRune(roomIDAlphabet, c) {
			return false
		}
	}
	return true
}

func isLowerHex(s string, n int) bool {
	if len(s) != n {
		return false
	}
	for _, c := range s {
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f')) {
			return false
		}
	}
	return true
}

func TestCreateJoinGetUpdateLeaveDeleteFlow(t *testing.T) {
	clk := newFakeClock(testEpoch)
	svc := newTestService(clk, 0)

	created, err := svc.Create("  Ведущий  ")
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	room := created.Room
	if !isAllowedRoomID(room.ID) {
		t.Fatalf("room id = %q, want %d chars from safe alphabet", room.ID, roomIDLength)
	}
	if !isLowerHex(created.HostKey, 32) {
		t.Fatalf("host key = %q, want 32 lowercase hex chars", created.HostKey)
	}
	if room.Version != 0 {
		t.Fatalf("version = %d, want 0", room.Version)
	}
	if room.State.Rate != 1.0 {
		t.Fatalf("default rate = %v, want 1.0", room.State.Rate)
	}
	if room.State.MediaTitle != "" || room.State.MediaURL != "" || room.State.PositionMS != 0 || room.State.IsPlaying {
		t.Fatalf("initial state not empty: %+v", room.State)
	}
	if room.State.UpdatedAtMS != testEpoch.UnixMilli() {
		t.Fatalf("state updated_at_ms = %d, want %d", room.State.UpdatedAtMS, testEpoch.UnixMilli())
	}
	if room.Members != 0 {
		t.Fatalf("members after create = %d, want 0", room.Members)
	}
	if room.UpdatedAt != "2027-01-01T12:00:00Z" {
		t.Fatalf("updated_at = %q", room.UpdatedAt)
	}
	if room.ExpiresAt != "2027-01-01T14:00:00Z" {
		t.Fatalf("expires_at = %q, want +2h", room.ExpiresAt)
	}

	first, err := svc.Join(room.ID, "Гость 1")
	if err != nil {
		t.Fatalf("Join first: %v", err)
	}
	if !isLowerHex(first.MemberID, 16) {
		t.Fatalf("member id = %q, want 16 hex chars", first.MemberID)
	}
	if first.Room.Members != 1 || first.Room.Version != 0 {
		t.Fatalf("room after first join = %+v", first.Room)
	}
	// Room IDs are matched case-insensitively.
	second, err := svc.Join(strings.ToLower(room.ID), "Гость 2")
	if err != nil {
		t.Fatalf("Join second: %v", err)
	}
	if second.MemberID == first.MemberID {
		t.Fatalf("member ids must be unique: %q", second.MemberID)
	}
	if second.Room.Members != 2 {
		t.Fatalf("members = %d, want 2", second.Room.Members)
	}

	got, err := svc.Get(room.ID, "")
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if got.Members != 2 || got.Version != 0 || got.ID != room.ID {
		t.Fatalf("Get room = %+v", got)
	}

	clk.Advance(30 * time.Second)
	updated, err := svc.UpdateState(room.ID, created.HostKey, StateUpdate{
		MediaTitle: "Матрица",
		MediaURL:   "https://cdn.example/movie.mkv",
		PositionMS: 1000,
		IsPlaying:  true,
		Rate:       1.25,
		Action:     "play",
	})
	if err != nil {
		t.Fatalf("UpdateState: %v", err)
	}
	if updated.Version != 1 {
		t.Fatalf("version = %d, want 1", updated.Version)
	}
	if updated.State.MediaTitle != "Матрица" || updated.State.MediaURL != "https://cdn.example/movie.mkv" {
		t.Fatalf("state media = %+v", updated.State)
	}
	if updated.State.PositionMS != 1000 || !updated.State.IsPlaying || updated.State.Rate != 1.25 || updated.State.Action != "play" {
		t.Fatalf("state = %+v", updated.State)
	}
	wantUpdated := testEpoch.Add(30 * time.Second)
	if updated.State.UpdatedAtMS != wantUpdated.UnixMilli() {
		t.Fatalf("state updated_at_ms = %d, want %d", updated.State.UpdatedAtMS, wantUpdated.UnixMilli())
	}
	if updated.ExpiresAt != wantUpdated.Add(2*time.Hour).Format(time.RFC3339) {
		t.Fatalf("expires_at = %q, want slid by update", updated.ExpiresAt)
	}
	if updated.Members != 2 {
		t.Fatalf("members = %d, want 2", updated.Members)
	}

	got, err = svc.Get(room.ID, first.MemberID)
	if err != nil {
		t.Fatalf("Get after update: %v", err)
	}
	if got.Version != 1 || got.State != updated.State {
		t.Fatalf("Get state mismatch: %+v vs %+v", got.State, updated.State)
	}

	if err := svc.Leave(room.ID, first.MemberID); err != nil {
		t.Fatalf("Leave: %v", err)
	}
	got, err = svc.Get(room.ID, "")
	if err != nil {
		t.Fatalf("Get after leave: %v", err)
	}
	if got.Members != 1 {
		t.Fatalf("members after leave = %d, want 1", got.Members)
	}

	if err := svc.Delete(room.ID, created.HostKey); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if _, err := svc.Get(room.ID, ""); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Get after delete error = %v, want ErrNotFound", err)
	}
	if _, err := svc.Join(room.ID, "Гость 3"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Join after delete error = %v, want ErrNotFound", err)
	}
}

func TestWrongHostKeyForbiddenAndStateUnchanged(t *testing.T) {
	clk := newFakeClock(testEpoch)
	svc := newTestService(clk, 0)
	created, err := svc.Create("Ведущий")
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	roomID, hostKey := created.Room.ID, created.HostKey
	if _, err := svc.Join(roomID, "Гость"); err != nil {
		t.Fatalf("Join: %v", err)
	}
	base, err := svc.UpdateState(roomID, hostKey, StateUpdate{
		MediaTitle: "Фильм", PositionMS: 100, IsPlaying: true, Action: "play",
	})
	if err != nil {
		t.Fatalf("UpdateState: %v", err)
	}

	wrongKeys := []string{"deadbeef", "", hostKey + "0", strings.ToUpper(hostKey)}
	for _, key := range wrongKeys {
		_, err := svc.UpdateState(roomID, key, StateUpdate{
			MediaTitle: "Взлом", PositionMS: 9999, IsPlaying: false, Action: "stop",
		})
		if !errors.Is(err, ErrForbidden) {
			t.Fatalf("UpdateState with key %q error = %v, want ErrForbidden", key, err)
		}
		if strings.Contains(err.Error(), hostKey) {
			t.Fatalf("error leaks host key: %s", err.Error())
		}
		if err := svc.Delete(roomID, key); !errors.Is(err, ErrForbidden) {
			t.Fatalf("Delete with key %q error = %v, want ErrForbidden", key, err)
		}
	}
	after, err := svc.Get(roomID, "")
	if err != nil {
		t.Fatalf("Get after forbidden attempts: %v", err)
	}
	if after.Version != base.Version || after.State != base.State {
		t.Fatalf("state changed after forbidden attempts: %+v vs %+v", after, base)
	}
}

func TestUnknownRoomNotFound(t *testing.T) {
	clk := newFakeClock(testEpoch)
	svc := newTestService(clk, 0)
	const unknown = "ZZZZZZ"
	if _, err := svc.Get(unknown, ""); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Get error = %v, want ErrNotFound", err)
	}
	if _, err := svc.Join(unknown, "Гость"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Join error = %v, want ErrNotFound", err)
	}
	if _, err := svc.UpdateState(unknown, "key", StateUpdate{PositionMS: 1}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("UpdateState error = %v, want ErrNotFound", err)
	}
	if err := svc.Leave(unknown, "member"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Leave error = %v, want ErrNotFound", err)
	}
	if err := svc.Delete(unknown, "key"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Delete error = %v, want ErrNotFound", err)
	}
	if _, err := svc.Get("", ""); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Get empty id error = %v, want ErrNotFound", err)
	}
}

func TestExpiredRoomNotFound(t *testing.T) {
	clk := newFakeClock(testEpoch)
	svc := newTestService(clk, 0)
	created, err := svc.Create("Ведущий")
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	id := created.Room.ID

	clk.Advance(time.Hour + 59*time.Minute)
	if _, err := svc.Get(id, ""); err != nil {
		t.Fatalf("Get before expiry: %v", err)
	}
	// Get without member id must not slide the idle expiry.
	clk.Advance(2 * time.Minute)
	if _, err := svc.Get(id, ""); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Get after expiry error = %v, want ErrNotFound", err)
	}
	if _, err := svc.Join(id, "Гость"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Join after expiry error = %v, want ErrNotFound", err)
	}
	if _, err := svc.UpdateState(id, created.HostKey, StateUpdate{PositionMS: 10}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("UpdateState after expiry error = %v, want ErrNotFound", err)
	}
	if err := svc.Delete(id, created.HostKey); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Delete after expiry error = %v, want ErrNotFound", err)
	}

	// Exactly at the expiry instant the room is already gone.
	other, err := svc.Create("Второй")
	if err != nil {
		t.Fatalf("Create second: %v", err)
	}
	clk.Advance(2 * time.Hour)
	if _, err := svc.Get(other.Room.ID, ""); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Get at exact expiry error = %v, want ErrNotFound", err)
	}
}

func TestMemberCap(t *testing.T) {
	clk := newFakeClock(testEpoch)
	svc := newTestService(clk, 0)
	created, err := svc.Create("Ведущий")
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	id := created.Room.ID
	ids := make(map[string]bool)
	for i := 0; i < maxMembers; i++ {
		res, err := svc.Join(id, "Гость")
		if err != nil {
			t.Fatalf("Join %d: %v", i, err)
		}
		if ids[res.MemberID] {
			t.Fatalf("duplicate member id %q", res.MemberID)
		}
		ids[res.MemberID] = true
		if res.Room.Members != i+1 {
			t.Fatalf("members = %d, want %d", res.Room.Members, i+1)
		}
	}
	if _, err := svc.Join(id, "Лишний"); !errors.Is(err, ErrRoomFull) {
		t.Fatalf("17th Join error = %v, want ErrRoomFull", err)
	}
	if room, err := svc.Get(id, ""); err != nil || room.Members != maxMembers {
		t.Fatalf("room members = %d, %v, want %d", room.Members, err, maxMembers)
	}
	// After members go idle (>60s) the room accepts new participants again.
	clk.Advance(memberIdleTTL + time.Second)
	res, err := svc.Join(id, "После паузы")
	if err != nil {
		t.Fatalf("Join after member expiry: %v", err)
	}
	if res.Room.Members != 1 {
		t.Fatalf("members after prune = %d, want 1", res.Room.Members)
	}
}

func TestRoomCapEviction(t *testing.T) {
	clk := newFakeClock(testEpoch)
	svc := newTestService(clk, 2)
	first, err := svc.Create("Первый")
	if err != nil {
		t.Fatalf("Create first: %v", err)
	}
	clk.Advance(time.Minute)
	second, err := svc.Create("Второй")
	if err != nil {
		t.Fatalf("Create second: %v", err)
	}
	clk.Advance(time.Minute)
	third, err := svc.Create("Третий")
	if err != nil {
		t.Fatalf("Create third (evicting oldest inactive): %v", err)
	}
	if first.Room.ID == second.Room.ID || second.Room.ID == third.Room.ID || first.Room.ID == third.Room.ID {
		t.Fatalf("room ids must be unique: %q %q %q", first.Room.ID, second.Room.ID, third.Room.ID)
	}
	if _, err := svc.Get(first.Room.ID, ""); !errors.Is(err, ErrNotFound) {
		t.Fatalf("oldest inactive room must be evicted, Get error = %v", err)
	}
	if _, err := svc.Get(second.Room.ID, ""); err != nil {
		t.Fatalf("second room must survive: %v", err)
	}
	if _, err := svc.Get(third.Room.ID, ""); err != nil {
		t.Fatalf("third room must exist: %v", err)
	}

	// Expired rooms are pruned before eviction is attempted.
	clk2 := newFakeClock(testEpoch)
	svc2 := newTestService(clk2, 1)
	expired, err := svc2.Create("Старый")
	if err != nil {
		t.Fatalf("Create expired: %v", err)
	}
	clk2.Advance(3 * time.Hour)
	fresh, err := svc2.Create("Новый")
	if err != nil {
		t.Fatalf("Create after expiry: %v", err)
	}
	if _, err := svc2.Get(expired.Room.ID, ""); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expired room must be gone: %v", err)
	}
	if _, err := svc2.Get(fresh.Room.ID, ""); err != nil {
		t.Fatalf("fresh room must exist: %v", err)
	}
}

func TestRoomCapFullWithActiveMembers(t *testing.T) {
	clk := newFakeClock(testEpoch)
	svc := newTestService(clk, 1)
	first, err := svc.Create("Первый")
	if err != nil {
		t.Fatalf("Create first: %v", err)
	}
	joined, err := svc.Join(first.Room.ID, "Гость")
	if err != nil {
		t.Fatalf("Join: %v", err)
	}
	if joined.Room.Members != 1 {
		t.Fatalf("members = %d, want 1", joined.Room.Members)
	}
	if _, err := svc.Create("Второй"); !errors.Is(err, ErrRoomFull) {
		t.Fatalf("Create over active room limit error = %v, want ErrRoomFull", err)
	}
	if _, err := svc.Get(first.Room.ID, ""); err != nil {
		t.Fatalf("active room must remain: %v", err)
	}
	// Once the member heartbeat expires the room is inactive and evictable.
	clk.Advance(memberIdleTTL + time.Second)
	second, err := svc.Create("Второй")
	if err != nil {
		t.Fatalf("Create after member expiry: %v", err)
	}
	if _, err := svc.Get(first.Room.ID, ""); !errors.Is(err, ErrNotFound) {
		t.Fatalf("inactive room must be evicted: %v", err)
	}
	if _, err := svc.Get(second.Room.ID, ""); err != nil {
		t.Fatalf("new room must exist: %v", err)
	}
}

func TestInvalidUpdatesLeaveStateUnchanged(t *testing.T) {
	clk := newFakeClock(testEpoch)
	svc := newTestService(clk, 0)
	created, err := svc.Create("Ведущий")
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	id, hostKey := created.Room.ID, created.HostKey
	baseline, err := svc.UpdateState(id, hostKey, StateUpdate{
		MediaTitle: "Базовый фильм",
		MediaURL:   "https://cdn.example/base.m3u8",
		PositionMS: 5000,
		IsPlaying:  true,
		Rate:       1.5,
		Action:     "play",
	})
	if err != nil {
		t.Fatalf("baseline UpdateState: %v", err)
	}

	longURL := "https://example.com/" + strings.Repeat("a", maxMediaURLLen)
	cases := []struct {
		name string
		upd  StateUpdate
	}{
		{"неизвестное действие", StateUpdate{Action: "rewind", PositionMS: 0}},
		{"отрицательная позиция", StateUpdate{Action: "seek", PositionMS: -1}},
		{"позиция больше 24 часов", StateUpdate{Action: "seek", PositionMS: maxPositionMS + 1}},
		{"скорость меньше 0.25", StateUpdate{Action: "play", Rate: 0.1}},
		{"скорость больше 4", StateUpdate{Action: "play", Rate: 4.5}},
		{"скорость NaN", StateUpdate{Action: "play", Rate: math.NaN()}},
		{"скорость +Inf", StateUpdate{Action: "play", Rate: math.Inf(1)}},
		{"скорость -Inf", StateUpdate{Action: "play", Rate: math.Inf(-1)}},
		{"название 301 символ", StateUpdate{Action: "media", MediaTitle: strings.Repeat("ж", maxMediaTitleRunes+1)}},
		{"ftp ссылка", StateUpdate{Action: "media", MediaURL: "ftp://example.com/video.mp4"}},
		{"javascript ссылка", StateUpdate{Action: "media", MediaURL: "javascript:alert(1)"}},
		{"ссылка без хоста", StateUpdate{Action: "media", MediaURL: "http://"}},
		{"ссылка с userinfo", StateUpdate{Action: "media", MediaURL: "https://user:pass@example.com/video.mp4"}},
		{"слишком длинная ссылка", StateUpdate{Action: "media", MediaURL: longURL}},
		{"ссылка не URL", StateUpdate{Action: "media", MediaURL: "не ссылка"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := svc.UpdateState(id, hostKey, tc.upd)
			if !errors.Is(err, ErrInvalid) {
				t.Fatalf("UpdateState error = %v, want ErrInvalid", err)
			}
			room, err := svc.Get(id, "")
			if err != nil {
				t.Fatalf("Get: %v", err)
			}
			if room.Version != baseline.Version || room.State != baseline.State {
				t.Fatalf("state mutated by invalid update: %+v vs %+v", room, baseline)
			}
		})
	}
}

func TestUpdateStateValidBoundaries(t *testing.T) {
	clk := newFakeClock(testEpoch)
	svc := newTestService(clk, 0)
	created, err := svc.Create("Ведущий")
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	id, hostKey := created.Room.ID, created.HostKey
	exactURL := "https://e.co/" + strings.Repeat("a", maxMediaURLLen-len("https://e.co/"))
	if len(exactURL) != maxMediaURLLen {
		t.Fatalf("test URL length = %d, want %d", len(exactURL), maxMediaURLLen)
	}
	room, err := svc.UpdateState(id, hostKey, StateUpdate{
		MediaTitle: strings.Repeat("ж", maxMediaTitleRunes),
		MediaURL:   exactURL,
		PositionMS: maxPositionMS,
		IsPlaying:  true,
		Rate:       4,
		Action:     "media",
	})
	if err != nil {
		t.Fatalf("UpdateState at max boundaries: %v", err)
	}
	if utf8.RuneCountInString(room.State.MediaTitle) != maxMediaTitleRunes || len(room.State.MediaURL) != maxMediaURLLen {
		t.Fatalf("boundary values not stored: title runes=%d url len=%d", utf8.RuneCountInString(room.State.MediaTitle), len(room.State.MediaURL))
	}
	if room.State.PositionMS != maxPositionMS || room.State.Rate != 4 {
		t.Fatalf("state = %+v", room.State)
	}
	room, err = svc.UpdateState(id, hostKey, StateUpdate{Action: "seek", PositionMS: 0, Rate: 0.25})
	if err != nil {
		t.Fatalf("UpdateState at min boundaries: %v", err)
	}
	if room.State.PositionMS != 0 || room.State.Rate != 0.25 {
		t.Fatalf("state = %+v", room.State)
	}
}

func TestUpdateStateSemantics(t *testing.T) {
	clk := newFakeClock(testEpoch)
	svc := newTestService(clk, 0)
	created, err := svc.Create("Ведущий")
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	id, hostKey := created.Room.ID, created.HostKey

	// Empty action defaults to "progress"; rate 0 keeps default 1.0.
	room, err := svc.UpdateState(id, hostKey, StateUpdate{PositionMS: 10, IsPlaying: false})
	if err != nil {
		t.Fatalf("UpdateState progress: %v", err)
	}
	if room.Version != 1 || room.State.Action != "progress" || room.State.Rate != 1.0 {
		t.Fatalf("room = %+v", room)
	}

	// Non-media actions set provided title/url and keep them when empty.
	room, err = svc.UpdateState(id, hostKey, StateUpdate{
		Action: "play", MediaTitle: "Фильм", MediaURL: "https://cdn.example/a.m3u8",
		PositionMS: 5000, IsPlaying: true, Rate: 0,
	})
	if err != nil {
		t.Fatalf("UpdateState play: %v", err)
	}
	if room.Version != 2 || room.State.Rate != 1.0 || room.State.MediaTitle != "Фильм" || room.State.MediaURL != "https://cdn.example/a.m3u8" {
		t.Fatalf("room = %+v", room)
	}

	// Empty title/url on seek keeps existing media info.
	room, err = svc.UpdateState(id, hostKey, StateUpdate{Action: "seek", PositionMS: 9000, IsPlaying: false, Rate: 1.5})
	if err != nil {
		t.Fatalf("UpdateState seek: %v", err)
	}
	if room.Version != 3 || room.State.Rate != 1.5 || room.State.MediaTitle != "Фильм" || room.State.MediaURL != "https://cdn.example/a.m3u8" || room.State.PositionMS != 9000 {
		t.Fatalf("room = %+v", room)
	}

	// Media action replaces title/url and applies position; rate 0 keeps 1.5.
	room, err = svc.UpdateState(id, hostKey, StateUpdate{
		Action: "media", MediaTitle: "Новый фильм", MediaURL: "https://cdn.example/b.mp4",
		PositionMS: 0, IsPlaying: true, Rate: 0,
	})
	if err != nil {
		t.Fatalf("UpdateState media: %v", err)
	}
	if room.Version != 4 || room.State.MediaTitle != "Новый фильм" || room.State.MediaURL != "https://cdn.example/b.mp4" || room.State.Rate != 1.5 {
		t.Fatalf("room = %+v", room)
	}

	// Media action with empty title/url clears them and resets position.
	room, err = svc.UpdateState(id, hostKey, StateUpdate{Action: "media", PositionMS: 700, Rate: 2})
	if err != nil {
		t.Fatalf("UpdateState media clear: %v", err)
	}
	if room.Version != 5 || room.State.MediaTitle != "" || room.State.MediaURL != "" || room.State.PositionMS != 700 || room.State.Rate != 2 {
		t.Fatalf("room = %+v", room)
	}

	// Pause keeps rate when 0 is sent; activity updates the timestamp.
	clk.Advance(30 * time.Second)
	room, err = svc.UpdateState(id, hostKey, StateUpdate{Action: "pause", PositionMS: 700, IsPlaying: false, Rate: 0})
	if err != nil {
		t.Fatalf("UpdateState pause: %v", err)
	}
	if room.Version != 6 || room.State.Rate != 2 || room.State.Action != "pause" || room.State.IsPlaying {
		t.Fatalf("room = %+v", room)
	}
	if room.State.UpdatedAtMS != testEpoch.Add(30*time.Second).UnixMilli() {
		t.Fatalf("updated_at_ms = %d, want clock value", room.State.UpdatedAtMS)
	}
	if room.UpdatedAt != testEpoch.Add(30*time.Second).Format(time.RFC3339) {
		t.Fatalf("updated_at = %q", room.UpdatedAt)
	}
}

func TestUpdateSlidesExpiry(t *testing.T) {
	clk := newFakeClock(testEpoch)
	svc := newTestService(clk, 0)
	created, err := svc.Create("Ведущий")
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	id, hostKey := created.Room.ID, created.HostKey
	clk.Advance(time.Hour)
	if _, err := svc.UpdateState(id, hostKey, StateUpdate{Action: "play", PositionMS: 1, IsPlaying: true}); err != nil {
		t.Fatalf("UpdateState: %v", err)
	}
	clk.Advance(time.Hour + 59*time.Minute)
	if _, err := svc.Get(id, ""); err != nil {
		t.Fatalf("Get before slid expiry: %v", err)
	}
	clk.Advance(2 * time.Minute)
	if _, err := svc.Get(id, ""); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Get after slid expiry error = %v, want ErrNotFound", err)
	}
}

func TestHeartbeatAndMemberPruning(t *testing.T) {
	clk := newFakeClock(testEpoch)
	svc := newTestService(clk, 0)
	created, err := svc.Create("Ведущий")
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	id := created.Room.ID
	first, err := svc.Join(id, "Первый")
	if err != nil {
		t.Fatalf("Join first: %v", err)
	}
	if _, err := svc.Join(id, "Второй"); err != nil {
		t.Fatalf("Join second: %v", err)
	}

	clk.Advance(30 * time.Second)
	room, err := svc.Get(id, first.MemberID)
	if err != nil {
		t.Fatalf("Get heartbeat: %v", err)
	}
	if room.Members != 2 {
		t.Fatalf("members = %d, want 2", room.Members)
	}

	// Second member is 70s idle, first member 40s idle.
	clk.Advance(40 * time.Second)
	room, err = svc.Get(id, "")
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if room.Members != 1 {
		t.Fatalf("members = %d, want 1 after pruning idle member", room.Members)
	}

	clk.Advance(21 * time.Second)
	room, err = svc.Get(id, "")
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if room.Members != 0 {
		t.Fatalf("members = %d, want 0 after all idle", room.Members)
	}

	// A member whose lastSeen is older than the idle window is pruned while
	// computing the view, so a later heartbeat with the same id is ignored.
	second, err := svc.Create("Второй")
	if err != nil {
		t.Fatalf("Create second: %v", err)
	}
	stale, err := svc.Join(second.Room.ID, "Спящий")
	if err != nil {
		t.Fatalf("Join stale: %v", err)
	}
	clk.Advance(memberIdleTTL + time.Second)
	room, err = svc.Get(second.Room.ID, "")
	if err != nil {
		t.Fatalf("Get after member idle: %v", err)
	}
	if room.Members != 0 {
		t.Fatalf("members = %d, want 0 after idle prune", room.Members)
	}
	room, err = svc.Get(second.Room.ID, stale.MemberID)
	if err != nil {
		t.Fatalf("Get pruned heartbeat: %v", err)
	}
	if room.Members != 0 {
		t.Fatalf("members = %d, want 0 for pruned member heartbeat", room.Members)
	}
}

func TestHeartbeatSlidesRoomExpiry(t *testing.T) {
	clk := newFakeClock(testEpoch)
	svc := newTestService(clk, 0)
	created, err := svc.Create("Ведущий")
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	id := created.Room.ID
	joined, err := svc.Join(id, "Гость")
	if err != nil {
		t.Fatalf("Join: %v", err)
	}
	clk.Advance(90 * time.Minute)
	if _, err := svc.Get(id, joined.MemberID); err != nil {
		t.Fatalf("Get heartbeat: %v", err)
	}
	clk.Advance(time.Hour)
	room, err := svc.Get(id, joined.MemberID)
	if err != nil {
		t.Fatalf("Get after slid expiry: %v", err)
	}
	if room.ExpiresAt != testEpoch.Add(90*time.Minute+time.Hour+2*time.Hour).Format(time.RFC3339) {
		t.Fatalf("expires_at = %q, want slid by heartbeat", room.ExpiresAt)
	}
	clk.Advance(2 * time.Hour)
	if _, err := svc.Get(id, ""); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Get after final expiry error = %v, want ErrNotFound", err)
	}
}

func TestLeaveIdempotent(t *testing.T) {
	clk := newFakeClock(testEpoch)
	svc := newTestService(clk, 0)
	created, err := svc.Create("Ведущий")
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	id := created.Room.ID
	first, err := svc.Join(id, "Первый")
	if err != nil {
		t.Fatalf("Join first: %v", err)
	}
	if _, err := svc.Join(id, "Второй"); err != nil {
		t.Fatalf("Join second: %v", err)
	}
	if err := svc.Leave(id, first.MemberID); err != nil {
		t.Fatalf("Leave first: %v", err)
	}
	if err := svc.Leave(id, first.MemberID); err != nil {
		t.Fatalf("Leave first again must be idempotent: %v", err)
	}
	if err := svc.Leave(id, "unknown-member"); err != nil {
		t.Fatalf("Leave unknown member must be no-op: %v", err)
	}
	if err := svc.Leave(id, ""); err != nil {
		t.Fatalf("Leave empty member must be no-op: %v", err)
	}
	room, err := svc.Get(id, "")
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if room.Members != 1 {
		t.Fatalf("members = %d, want 1", room.Members)
	}
}

func TestHostKeyNeverExposed(t *testing.T) {
	clk := newFakeClock(testEpoch)
	svc := newTestService(clk, 0)
	created, err := svc.Create("Ведущий")
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	hostKey := created.HostKey
	roomJSON, err := json.Marshal(created.Room)
	if err != nil {
		t.Fatalf("marshal Room: %v", err)
	}
	if strings.Contains(string(roomJSON), hostKey) || strings.Contains(string(roomJSON), "host_key") {
		t.Fatalf("Room JSON exposes host key: %s", roomJSON)
	}
	var raw map[string]any
	if err := json.Unmarshal(roomJSON, &raw); err != nil {
		t.Fatalf("unmarshal Room JSON: %v", err)
	}
	for _, key := range []string{"room_id", "version", "state", "members", "updated_at", "expires_at"} {
		if _, ok := raw[key]; !ok {
			t.Fatalf("Room JSON missing key %q: %s", key, roomJSON)
		}
	}
	if len(raw) != 6 {
		t.Fatalf("Room JSON has unexpected keys: %s", roomJSON)
	}

	joined, err := svc.Join(created.Room.ID, "Гость")
	if err != nil {
		t.Fatalf("Join: %v", err)
	}
	joinJSON, err := json.Marshal(joined)
	if err != nil {
		t.Fatalf("marshal JoinResult: %v", err)
	}
	if strings.Contains(string(joinJSON), hostKey) {
		t.Fatalf("JoinResult JSON exposes host key: %s", joinJSON)
	}
	createJSON, err := json.Marshal(created)
	if err != nil {
		t.Fatalf("marshal CreateResult: %v", err)
	}
	var createRaw map[string]any
	if err := json.Unmarshal(createJSON, &createRaw); err != nil {
		t.Fatalf("unmarshal CreateResult: %v", err)
	}
	if createRaw["host_key"] != hostKey {
		t.Fatalf("CreateResult host_key = %v, want host key", createRaw["host_key"])
	}

	_, err = svc.UpdateState(created.Room.ID, "wrong-key", StateUpdate{PositionMS: 1})
	if !errors.Is(err, ErrForbidden) {
		t.Fatalf("UpdateState error = %v, want ErrForbidden", err)
	}
	if strings.Contains(err.Error(), hostKey) {
		t.Fatalf("error leaks host key: %s", err.Error())
	}
}

func TestJSONFieldNames(t *testing.T) {
	clk := newFakeClock(testEpoch)
	svc := newTestService(clk, 0)
	created, err := svc.Create("Ведущий")
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	room, err := svc.UpdateState(created.Room.ID, created.HostKey, StateUpdate{
		MediaTitle: "Фильм", MediaURL: "https://cdn.example/v.m3u8", PositionMS: 42, IsPlaying: true, Rate: 1.5, Action: "play",
	})
	if err != nil {
		t.Fatalf("UpdateState: %v", err)
	}
	raw, err := json.Marshal(room)
	if err != nil {
		t.Fatalf("marshal room: %v", err)
	}
	var parsed struct {
		RoomID string `json:"room_id"`
		State  struct {
			MediaTitle  string  `json:"media_title"`
			MediaURL    string  `json:"media_url"`
			PositionMS  int64   `json:"position_ms"`
			IsPlaying   bool    `json:"is_playing"`
			Rate        float64 `json:"rate"`
			Action      string  `json:"action"`
			UpdatedAtMS int64   `json:"updated_at_ms"`
		} `json:"state"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		t.Fatalf("unmarshal room JSON: %v (%s)", err, raw)
	}
	if parsed.RoomID != created.Room.ID || parsed.State.MediaTitle != "Фильм" || parsed.State.MediaURL != "https://cdn.example/v.m3u8" ||
		parsed.State.PositionMS != 42 || !parsed.State.IsPlaying || parsed.State.Rate != 1.5 || parsed.State.Action != "play" ||
		parsed.State.UpdatedAtMS == 0 {
		t.Fatalf("decoded room = %+v (%s)", parsed, raw)
	}
	updateJSON, err := json.Marshal(StateUpdate{MediaTitle: "Фильм", PositionMS: 42, IsPlaying: true, Action: "play"})
	if err != nil {
		t.Fatalf("marshal StateUpdate: %v", err)
	}
	for _, field := range []string{`"media_title"`, `"position_ms"`, `"is_playing"`, `"action"`} {
		if !strings.Contains(string(updateJSON), field) {
			t.Fatalf("StateUpdate JSON missing %s: %s", field, updateJSON)
		}
	}
	if strings.Contains(string(updateJSON), `"media_url"`) || strings.Contains(string(updateJSON), `"rate"`) {
		t.Fatalf("StateUpdate JSON must omit empty optional fields: %s", updateJSON)
	}
}

func TestCleanupRemovesExpiredRoomsAndStaleMembers(t *testing.T) {
	clk := newFakeClock(testEpoch)
	svc := newTestService(clk, 0)
	created, err := svc.Create("Ведущий")
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if _, err := svc.Join(created.Room.ID, "Гость"); err != nil {
		t.Fatalf("Join: %v", err)
	}
	clk.Advance(memberIdleTTL + time.Second)
	svc.Cleanup()
	if n := len(svc.rooms[created.Room.ID].members); n != 0 {
		t.Fatalf("stale members after Cleanup = %d, want 0", n)
	}
	clk.Advance(2 * time.Hour)
	svc.Cleanup()
	if n := len(svc.rooms); n != 0 {
		t.Fatalf("expired rooms after Cleanup = %d, want 0", n)
	}
	if _, err := svc.Get(created.Room.ID, ""); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Get after Cleanup error = %v, want ErrNotFound", err)
	}
}

func TestNameSanitization(t *testing.T) {
	if got := sanitizeName("  Иван  "); got != "Иван" {
		t.Fatalf("sanitizeName trim = %q, want Иван", got)
	}
	long := strings.Repeat("я", maxNameRunes+20)
	got := sanitizeName("  " + long + "  ")
	if utf8.RuneCountInString(got) != maxNameRunes {
		t.Fatalf("sanitizeName runes = %d, want %d", utf8.RuneCountInString(got), maxNameRunes)
	}
	if strings.TrimSpace(got) != got {
		t.Fatalf("sanitizeName must trim result: %q", got)
	}

	clk := newFakeClock(testEpoch)
	svc := newTestService(clk, 0)
	created, err := svc.Create("  " + long + "  ")
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if utf8.RuneCountInString(svc.rooms[created.Room.ID].hostName) != maxNameRunes {
		t.Fatalf("stored host name runes = %d, want %d", utf8.RuneCountInString(svc.rooms[created.Room.ID].hostName), maxNameRunes)
	}
	joined, err := svc.Join(created.Room.ID, "  Гость  ")
	if err != nil {
		t.Fatalf("Join: %v", err)
	}
	if m := svc.rooms[created.Room.ID].members[joined.MemberID]; m == nil || m.name != "Гость" {
		t.Fatalf("stored member = %+v, want trimmed name Гость", m)
	}
}

func TestDefaultOptions(t *testing.T) {
	clk := newFakeClock(testEpoch)
	svc := New(Options{Now: clk.Now})
	created, err := svc.Create("Ведущий")
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if created.Room.ExpiresAt != testEpoch.Add(defaultTTL).Format(time.RFC3339) {
		t.Fatalf("expires_at = %q, want default +2h", created.Room.ExpiresAt)
	}
	clk.Advance(defaultTTL - time.Minute)
	if _, err := svc.Get(created.Room.ID, ""); err != nil {
		t.Fatalf("Get before default TTL: %v", err)
	}
	clk.Advance(2 * time.Minute)
	if _, err := svc.Get(created.Room.ID, ""); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Get after default TTL error = %v, want ErrNotFound", err)
	}

	// Default room cap is 200: the 201st room evicts the oldest inactive one.
	svc2 := New(Options{Now: clk.Now})
	var firstID string
	var lastID string
	for i := 0; i < defaultMaxRooms+1; i++ {
		res, err := svc2.Create("Комната")
		if err != nil {
			t.Fatalf("Create %d: %v", i, err)
		}
		if i == 0 {
			firstID = res.Room.ID
		}
		lastID = res.Room.ID
		clk.Advance(time.Second)
	}
	if n := len(svc2.rooms); n != defaultMaxRooms {
		t.Fatalf("rooms = %d, want default cap %d", n, defaultMaxRooms)
	}
	if _, err := svc2.Get(firstID, ""); !errors.Is(err, ErrNotFound) {
		t.Fatalf("oldest room must be evicted under default cap: %v", err)
	}
	if _, err := svc2.Get(lastID, ""); err != nil {
		t.Fatalf("newest room must exist: %v", err)
	}
}

func TestUpdateStateAfterExpiryWithWrongKeyReturnsNotFound(t *testing.T) {
	clk := newFakeClock(testEpoch)
	svc := newTestService(clk, 0)
	created, err := svc.Create("Ведущий")
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	clk.Advance(2 * time.Hour)
	if _, err := svc.UpdateState(created.Room.ID, "wrong", StateUpdate{PositionMS: 1}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("UpdateState error = %v, want ErrNotFound for expired room", err)
	}
}

func TestConcurrentUpdatesAndReads(t *testing.T) {
	svc := New(Options{MaxRooms: 100})
	created, err := svc.Create("Ведущий")
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	id, hostKey := created.Room.ID, created.HostKey
	if _, err := svc.Join(id, "Базовый"); err != nil {
		t.Fatalf("Join: %v", err)
	}

	const (
		updaterWorkers   = 20
		updatesPerWorker = 10
		getWorkers       = 10
		joinWorkers      = 5
	)
	var wg sync.WaitGroup
	errCh := make(chan error, updaterWorkers+getWorkers+joinWorkers)
	for g := 0; g < updaterWorkers; g++ {
		wg.Add(1)
		go func(g int) {
			defer wg.Done()
			for i := 0; i < updatesPerWorker; i++ {
				_, err := svc.UpdateState(id, hostKey, StateUpdate{
					Action: "progress", PositionMS: int64(g*1000 + i), IsPlaying: true, Rate: 1,
				})
				if err != nil {
					errCh <- err
					return
				}
			}
		}(g)
	}
	for g := 0; g < getWorkers; g++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < updatesPerWorker; i++ {
				if _, err := svc.Get(id, ""); err != nil {
					errCh <- err
					return
				}
			}
		}()
	}
	for g := 0; g < joinWorkers; g++ {
		wg.Add(1)
		go func(g int) {
			defer wg.Done()
			if _, err := svc.Join(id, "Гость"); err != nil {
				errCh <- err
			}
		}(g)
	}
	wg.Wait()
	close(errCh)
	for err := range errCh {
		t.Fatalf("concurrent operation error: %v", err)
	}
	final, err := svc.Get(id, "")
	if err != nil {
		t.Fatalf("Get final: %v", err)
	}
	if final.Version != updaterWorkers*updatesPerWorker {
		t.Fatalf("version = %d, want %d", final.Version, updaterWorkers*updatesPerWorker)
	}
	if final.Members != 1+joinWorkers {
		t.Fatalf("members = %d, want %d", final.Members, 1+joinWorkers)
	}
	if final.State.PositionMS < 0 || final.State.PositionMS >= int64(updaterWorkers*1000) {
		t.Fatalf("position = %d out of expected range", final.State.PositionMS)
	}
}

func TestConcurrentCreatesAreUnique(t *testing.T) {
	svc := New(Options{MaxRooms: 500})
	const workers = 40
	var wg sync.WaitGroup
	results := make(chan CreateResult, workers)
	errCh := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			res, err := svc.Create("Ведущий")
			if err != nil {
				errCh <- err
				return
			}
			results <- res
		}()
	}
	wg.Wait()
	close(results)
	close(errCh)
	for err := range errCh {
		t.Fatalf("Create error: %v", err)
	}
	ids := make(map[string]bool)
	keys := make(map[string]bool)
	for res := range results {
		if !isAllowedRoomID(res.Room.ID) {
			t.Fatalf("invalid room id %q", res.Room.ID)
		}
		if !isLowerHex(res.HostKey, 32) {
			t.Fatalf("invalid host key %q", res.HostKey)
		}
		if ids[res.Room.ID] {
			t.Fatalf("duplicate room id %q", res.Room.ID)
		}
		if keys[res.HostKey] {
			t.Fatalf("duplicate host key %q", res.HostKey)
		}
		ids[res.Room.ID] = true
		keys[res.HostKey] = true
	}
	if len(ids) != workers {
		t.Fatalf("unique rooms = %d, want %d", len(ids), workers)
	}
}
