// Package syncplay implements in-memory watch-together rooms with short-lived
// membership, versioned playback state and idle expiry. All operations are
// safe for concurrent use and never expose the host key in room views.
package syncplay

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"math"
	"net/url"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

const (
	defaultTTL      = 2 * time.Hour
	defaultMaxRooms = 200
	maxMembers      = 16
	memberIdleTTL   = 60 * time.Second

	roomIDLength = 6
	// roomIDAlphabet excludes 0/O and 1/I to keep spoken/typed room codes
	// unambiguous. Length is 32, so byte&31 maps uniformly.
	roomIDAlphabet = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789"

	maxPositionMS      = int64(24 * time.Hour / time.Millisecond)
	maxMediaTitleRunes = 300
	maxMediaURLLen     = 2048
	maxNameRunes       = 60
	maxPositionHours   = 24

	minRate = 0.25
	maxRate = 4.0
)

// Sentinel errors returned (wrapped) by Service methods.
var (
	ErrNotFound  = errors.New("комната не найдена")
	ErrForbidden = errors.New("доступ запрещён")
	ErrInvalid   = errors.New("некорректные параметры")
	ErrRoomFull  = errors.New("комната заполнена")
)

// State is the shared playback state of a room. Action is one of
// play|pause|seek|media|progress; Rate defaults to 1.0.
type State struct {
	MediaTitle  string  `json:"media_title"`
	MediaURL    string  `json:"media_url,omitempty"`
	PositionMS  int64   `json:"position_ms"`
	IsPlaying   bool    `json:"is_playing"`
	Rate        float64 `json:"rate"`
	Action      string  `json:"action"`
	UpdatedAtMS int64   `json:"updated_at_ms"`
}

// Room is the public view of a room. It never contains the host key.
type Room struct {
	ID        string `json:"room_id"`
	Version   int    `json:"version"`
	State     State  `json:"state"`
	Members   int    `json:"members"`
	UpdatedAt string `json:"updated_at"`
	ExpiresAt string `json:"expires_at"`
}

// CreateResult is returned once by Create and carries the host key.
type CreateResult struct {
	Room    Room   `json:"room"`
	HostKey string `json:"host_key"`
}

// JoinResult is returned by Join.
type JoinResult struct {
	MemberID string `json:"member_id"`
	Room     Room   `json:"room"`
}

// StateUpdate is a host state change. Rate 0 keeps the current rate; an empty
// Action is treated as "progress"; empty MediaTitle/MediaURL keep the current
// values except for the "media" action which replaces them.
type StateUpdate struct {
	MediaTitle string  `json:"media_title,omitempty"`
	MediaURL   string  `json:"media_url,omitempty"`
	PositionMS int64   `json:"position_ms"`
	IsPlaying  bool    `json:"is_playing"`
	Rate       float64 `json:"rate,omitempty"`
	Action     string  `json:"action,omitempty"`
}

// Options configures the service. Zero values select defaults: TTL 2h,
// MaxRooms 200, real clock, crypto/rand.
type Options struct {
	TTL      time.Duration
	MaxRooms int
	Now      func() time.Time
	Rand     io.Reader
}

type member struct {
	name     string
	lastSeen time.Time
}

type room struct {
	id           string
	hostKey      string
	hostName     string
	version      int
	state        State
	members      map[string]*member
	createdAt    time.Time
	lastActivity time.Time
	expiresAt    time.Time
}

// Service owns all watch-together rooms.
type Service struct {
	mu       sync.Mutex
	ttl      time.Duration
	maxRooms int
	now      func() time.Time
	rand     io.Reader
	rooms    map[string]*room
}

// New creates a syncplay service. Injected Rand must be deterministic only in
// tests; ID generation happens under the service mutex.
func New(opts Options) *Service {
	ttl := opts.TTL
	if ttl <= 0 {
		ttl = defaultTTL
	}
	maxRooms := opts.MaxRooms
	if maxRooms <= 0 {
		maxRooms = defaultMaxRooms
	}
	now := opts.Now
	if now == nil {
		now = time.Now
	}
	rnd := opts.Rand
	if rnd == nil {
		rnd = rand.Reader
	}
	return &Service{
		ttl:      ttl,
		maxRooms: maxRooms,
		now:      now,
		rand:     rnd,
		rooms:    make(map[string]*room),
	}
}

// Create opens a new room and returns its initial view with the host key.
// The host is not counted in Room.Members until participants join.
func (s *Service) Create(hostName string) (CreateResult, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	s.pruneLocked(now)
	if len(s.rooms) >= s.maxRooms {
		s.evictInactiveLocked(now)
		if len(s.rooms) >= s.maxRooms {
			return CreateResult{}, fmt.Errorf("%w: достигнут лимит активных комнат", ErrRoomFull)
		}
	}
	id, err := s.newRoomIDLocked()
	if err != nil {
		return CreateResult{}, err
	}
	hostKey, err := s.randomHexLocked(16)
	if err != nil {
		return CreateResult{}, err
	}
	r := &room{
		id:           id,
		hostKey:      hostKey,
		hostName:     sanitizeName(hostName),
		version:      0,
		state:        State{Rate: 1.0, UpdatedAtMS: now.UnixMilli()},
		members:      make(map[string]*member),
		createdAt:    now,
		lastActivity: now,
		expiresAt:    now.Add(s.ttl),
	}
	s.rooms[id] = r
	return CreateResult{Room: s.viewLocked(r, now), HostKey: hostKey}, nil
}

// Join adds a participant to an existing room (cap 16 active members) and
// returns the member identifier together with the current room view.
func (s *Service) Join(id, name string) (JoinResult, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	s.pruneLocked(now)
	r, ok := s.roomLocked(id)
	if !ok {
		return JoinResult{}, fmt.Errorf("%w: комната не найдена или срок действия истёк", ErrNotFound)
	}
	s.pruneMembersLocked(r, now)
	if len(r.members) >= maxMembers {
		return JoinResult{}, fmt.Errorf("%w: в комнате уже %d участников", ErrRoomFull, maxMembers)
	}
	memberID, err := s.randomHexLocked(8)
	if err != nil {
		return JoinResult{}, err
	}
	for s.memberExistsLocked(r, memberID) {
		memberID, err = s.randomHexLocked(8)
		if err != nil {
			return JoinResult{}, err
		}
	}
	r.members[memberID] = &member{name: sanitizeName(name), lastSeen: now}
	r.lastActivity = now
	r.expiresAt = now.Add(s.ttl)
	return JoinResult{MemberID: memberID, Room: s.viewLocked(r, now)}, nil
}

// Get returns the room view. When memberID matches an active member its
// heartbeat is refreshed and the room idle timer slides.
func (s *Service) Get(id, memberID string) (Room, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	s.pruneLocked(now)
	r, ok := s.roomLocked(id)
	if !ok {
		return Room{}, fmt.Errorf("%w: комната не найдена или срок действия истёк", ErrNotFound)
	}
	// A known member heartbeat refreshes lastSeen before stale members are
	// pruned while computing the view; unknown or already pruned ids are
	// ignored. Heartbeats also slide the room idle timer.
	if memberID = strings.TrimSpace(memberID); memberID != "" {
		if m, exists := r.members[memberID]; exists {
			m.lastSeen = now
			r.lastActivity = now
			r.expiresAt = now.Add(s.ttl)
		}
	}
	return s.viewLocked(r, now), nil
}

// UpdateState applies a host state change. The host key is compared in
// constant time; invalid updates leave the state and version untouched.
func (s *Service) UpdateState(id, hostKey string, upd StateUpdate) (Room, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	s.pruneLocked(now)
	r, ok := s.roomLocked(id)
	if !ok {
		return Room{}, fmt.Errorf("%w: комната не найдена или срок действия истёк", ErrNotFound)
	}
	if subtle.ConstantTimeCompare([]byte(hostKey), []byte(r.hostKey)) != 1 {
		return Room{}, fmt.Errorf("%w: неверный ключ ведущего", ErrForbidden)
	}

	action := strings.ToLower(strings.TrimSpace(upd.Action))
	if action == "" {
		action = "progress"
	}
	switch action {
	case "play", "pause", "seek", "media", "progress":
	default:
		return Room{}, fmt.Errorf("%w: неизвестное действие обновления", ErrInvalid)
	}
	if upd.PositionMS < 0 || upd.PositionMS > maxPositionMS {
		return Room{}, fmt.Errorf("%w: позиция вне допустимого диапазона (0..%d ч)", ErrInvalid, maxPositionHours)
	}
	if math.IsNaN(upd.Rate) || math.IsInf(upd.Rate, 0) {
		return Room{}, fmt.Errorf("%w: некорректная скорость воспроизведения", ErrInvalid)
	}
	if upd.Rate != 0 && (upd.Rate < minRate || upd.Rate > maxRate) {
		return Room{}, fmt.Errorf("%w: скорость воспроизведения должна быть от 0.25 до 4", ErrInvalid)
	}
	title := strings.TrimSpace(upd.MediaTitle)
	if utf8.RuneCountInString(title) > maxMediaTitleRunes {
		return Room{}, fmt.Errorf("%w: слишком длинное название (максимум %d символов)", ErrInvalid, maxMediaTitleRunes)
	}
	mediaURL := strings.TrimSpace(upd.MediaURL)
	if mediaURL != "" && !validMediaURL(mediaURL) {
		return Room{}, fmt.Errorf("%w: некорректная ссылка на медиа", ErrInvalid)
	}

	next := r.state
	next.Action = action
	next.PositionMS = upd.PositionMS
	next.IsPlaying = upd.IsPlaying
	if upd.Rate != 0 {
		next.Rate = upd.Rate
	}
	if next.Rate == 0 {
		next.Rate = 1.0
	}
	if action == "media" {
		next.MediaTitle = title
		next.MediaURL = mediaURL
	} else {
		if title != "" {
			next.MediaTitle = title
		}
		if mediaURL != "" {
			next.MediaURL = mediaURL
		}
	}
	next.UpdatedAtMS = now.UnixMilli()
	r.state = next
	r.version++
	r.lastActivity = now
	r.expiresAt = now.Add(s.ttl)
	return s.viewLocked(r, now), nil
}

// Leave removes a participant from the room. Removing an unknown member is a
// no-op; an unknown or expired room yields ErrNotFound.
func (s *Service) Leave(id, memberID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	s.pruneLocked(now)
	r, ok := s.roomLocked(id)
	if !ok {
		return fmt.Errorf("%w: комната не найдена или срок действия истёк", ErrNotFound)
	}
	delete(r.members, strings.TrimSpace(memberID))
	return nil
}

// Delete removes the room after verifying the host key.
func (s *Service) Delete(id, hostKey string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	s.pruneLocked(now)
	r, ok := s.roomLocked(id)
	if !ok {
		return fmt.Errorf("%w: комната не найдена или срок действия истёк", ErrNotFound)
	}
	if subtle.ConstantTimeCompare([]byte(hostKey), []byte(r.hostKey)) != 1 {
		return fmt.Errorf("%w: неверный ключ ведущего", ErrForbidden)
	}
	delete(s.rooms, r.id)
	return nil
}

// Cleanup removes expired rooms and stale member records. All other methods
// perform the same lazy cleanup before acting; Cleanup is exposed for tests
// and periodic maintenance callers.
func (s *Service) Cleanup() {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	s.pruneLocked(now)
	for _, r := range s.rooms {
		s.pruneMembersLocked(r, now)
	}
}

func (s *Service) roomLocked(id string) (*room, bool) {
	key := strings.ToUpper(strings.TrimSpace(id))
	r, ok := s.rooms[key]
	return r, ok
}

func (s *Service) pruneLocked(now time.Time) {
	for id, r := range s.rooms {
		if !now.Before(r.expiresAt) {
			delete(s.rooms, id)
		}
	}
}

func (s *Service) pruneMembersLocked(r *room, now time.Time) {
	for id, m := range r.members {
		if now.Sub(m.lastSeen) > memberIdleTTL {
			delete(r.members, id)
		}
	}
}

func (s *Service) evictInactiveLocked(now time.Time) {
	for len(s.rooms) >= s.maxRooms {
		var oldestID string
		var oldest time.Time
		for id, r := range s.rooms {
			s.pruneMembersLocked(r, now)
			if len(r.members) > 0 {
				continue
			}
			if oldestID == "" || r.lastActivity.Before(oldest) ||
				(r.lastActivity.Equal(oldest) && id < oldestID) {
				oldestID = id
				oldest = r.lastActivity
			}
		}
		if oldestID == "" {
			return
		}
		delete(s.rooms, oldestID)
	}
}

func (s *Service) viewLocked(r *room, now time.Time) Room {
	s.pruneMembersLocked(r, now)
	return Room{
		ID:        r.id,
		Version:   r.version,
		State:     r.state,
		Members:   len(r.members),
		UpdatedAt: r.lastActivity.UTC().Format(time.RFC3339),
		ExpiresAt: r.expiresAt.UTC().Format(time.RFC3339),
	}
}

func (s *Service) memberExistsLocked(r *room, memberID string) bool {
	_, ok := r.members[memberID]
	return ok
}

func (s *Service) randomHexLocked(nBytes int) (string, error) {
	buf := make([]byte, nBytes)
	if _, err := io.ReadFull(s.rand, buf); err != nil {
		return "", fmt.Errorf("не удалось сгенерировать идентификатор: %w", err)
	}
	return hex.EncodeToString(buf), nil
}

func (s *Service) newRoomIDLocked() (string, error) {
	buf := make([]byte, roomIDLength)
	for attempt := 0; attempt < 64; attempt++ {
		if _, err := io.ReadFull(s.rand, buf); err != nil {
			return "", fmt.Errorf("не удалось сгенерировать идентификатор комнаты: %w", err)
		}
		var b strings.Builder
		b.Grow(roomIDLength)
		for _, v := range buf {
			b.WriteByte(roomIDAlphabet[int(v)&31])
		}
		id := b.String()
		if _, exists := s.rooms[id]; !exists {
			return id, nil
		}
	}
	return "", errors.New("не удалось подобрать уникальный идентификатор комнаты")
}

func sanitizeName(raw string) string {
	name := strings.TrimSpace(raw)
	if utf8.RuneCountInString(name) <= maxNameRunes {
		return name
	}
	runes := []rune(name)
	return strings.TrimSpace(string(runes[:maxNameRunes]))
}

func validMediaURL(raw string) bool {
	if len(raw) > maxMediaURLLen {
		return false
	}
	parsed, err := url.Parse(raw)
	if err != nil {
		return false
	}
	if parsed.Scheme != "http" && parsed.Scheme != "https" {
		return false
	}
	if parsed.Host == "" || parsed.User != nil {
		return false
	}
	return true
}
