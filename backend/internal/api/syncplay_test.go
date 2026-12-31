package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"go.uber.org/zap"

	"github.com/thodstein/omnicinema/backend/internal/syncplay"
)

func newSyncPlayTestRouter(svc *syncplay.Service) *gin.Engine {
	router := gin.New()
	logger := zap.NewNop()
	router.POST("/api/v1/syncplay/rooms", syncplayCreateHandler(svc, logger))
	router.GET("/api/v1/syncplay/rooms/:id", syncplayGetHandler(svc, logger))
	router.POST("/api/v1/syncplay/rooms/:id/state", syncplayUpdateStateHandler(svc, logger))
	router.POST("/api/v1/syncplay/rooms/:id/join", syncplayJoinHandler(svc, logger))
	router.POST("/api/v1/syncplay/rooms/:id/leave", syncplayLeaveHandler(svc, logger))
	router.DELETE("/api/v1/syncplay/rooms/:id", syncplayDeleteHandler(svc, logger))
	return router
}

func syncplayRequest(t *testing.T, router *gin.Engine, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	return rec
}

func decodeRoom(t *testing.T, rec *httptest.ResponseRecorder) syncplay.Room {
	t.Helper()
	var room syncplay.Room
	if err := json.Unmarshal(rec.Body.Bytes(), &room); err != nil {
		t.Fatalf("decode room: %v (%s)", err, rec.Body.String())
	}
	return room
}

func TestSyncPlayNilService503(t *testing.T) {
	router := newSyncPlayTestRouter(nil)
	cases := []struct {
		method string
		path   string
		body   string
	}{
		{http.MethodPost, "/api/v1/syncplay/rooms", "{}"},
		{http.MethodGet, "/api/v1/syncplay/rooms/ABC123", ""},
		{http.MethodPost, "/api/v1/syncplay/rooms/ABC123/state", `{"host_key":"k"}`},
		{http.MethodPost, "/api/v1/syncplay/rooms/ABC123/join", "{}"},
		{http.MethodPost, "/api/v1/syncplay/rooms/ABC123/leave", `{"member_id":"m"}`},
		{http.MethodDelete, "/api/v1/syncplay/rooms/ABC123", `{"host_key":"k"}`},
	}
	for _, tc := range cases {
		rec := syncplayRequest(t, router, tc.method, tc.path, tc.body)
		if rec.Code != http.StatusServiceUnavailable {
			t.Errorf("%s %s status = %d, want 503", tc.method, tc.path, rec.Code)
		}
	}
}

func TestSyncPlayFullFlow(t *testing.T) {
	svc := syncplay.New(syncplay.Options{})
	router := newSyncPlayTestRouter(svc)

	createRec := syncplayRequest(t, router, http.MethodPost, "/api/v1/syncplay/rooms", `{"host_name":"Гостиная"}`)
	if createRec.Code != http.StatusOK {
		t.Fatalf("create status = %d, body=%s", createRec.Code, createRec.Body.String())
	}
	var created struct {
		Room    syncplay.Room `json:"room"`
		HostKey string        `json:"host_key"`
	}
	if err := json.Unmarshal(createRec.Body.Bytes(), &created); err != nil {
		t.Fatalf("decode create: %v", err)
	}
	if created.HostKey == "" || len(created.Room.ID) != 6 {
		t.Fatalf("unexpected create result: %+v", created)
	}
	roomID := created.Room.ID

	joinRec := syncplayRequest(t, router, http.MethodPost, "/api/v1/syncplay/rooms/"+roomID+"/join", `{"name":"Диван"}`)
	if joinRec.Code != http.StatusOK {
		t.Fatalf("join status = %d, body=%s", joinRec.Code, joinRec.Body.String())
	}
	var joined syncplay.JoinResult
	if err := json.Unmarshal(joinRec.Body.Bytes(), &joined); err != nil {
		t.Fatalf("decode join: %v", err)
	}
	if joined.MemberID == "" {
		t.Fatalf("missing member id")
	}

	getRec := syncplayRequest(t, router, http.MethodGet, "/api/v1/syncplay/rooms/"+roomID+"?member_id="+joined.MemberID, "")
	if getRec.Code != http.StatusOK {
		t.Fatalf("get status = %d, body=%s", getRec.Code, getRec.Body.String())
	}
	if strings.Contains(getRec.Body.String(), created.HostKey) {
		t.Fatalf("room view leaked host key")
	}
	room := decodeRoom(t, getRec)
	// The host is not counted in Room.Members; only joined participants are.
	if room.Members != 1 {
		t.Fatalf("members = %d, want 1", room.Members)
	}

	updateBody := `{"host_key":"` + created.HostKey + `","media_title":"Матрица","media_url":"http://hub/stream/1","position_ms":42000,"is_playing":true,"rate":1.0,"action":"play"}`
	updateRec := syncplayRequest(t, router, http.MethodPost, "/api/v1/syncplay/rooms/"+roomID+"/state", updateBody)
	if updateRec.Code != http.StatusOK {
		t.Fatalf("update status = %d, body=%s", updateRec.Code, updateRec.Body.String())
	}
	updated := decodeRoom(t, updateRec)
	if updated.Version != 1 || updated.State.MediaTitle != "Матрица" || !updated.State.IsPlaying || updated.State.PositionMS != 42000 {
		t.Fatalf("unexpected updated room: %+v", updated)
	}

	wrongKeyRec := syncplayRequest(t, router, http.MethodPost, "/api/v1/syncplay/rooms/"+roomID+"/state",
		`{"host_key":"deadbeef","position_ms":1000,"is_playing":false,"action":"pause"}`)
	if wrongKeyRec.Code != http.StatusForbidden {
		t.Fatalf("wrong host key status = %d, want 403", wrongKeyRec.Code)
	}

	leaveRec := syncplayRequest(t, router, http.MethodPost, "/api/v1/syncplay/rooms/"+roomID+"/leave",
		`{"member_id":"`+joined.MemberID+`"}`)
	if leaveRec.Code != http.StatusOK || !strings.Contains(leaveRec.Body.String(), `"left":true`) {
		t.Fatalf("leave = %d %s", leaveRec.Code, leaveRec.Body.String())
	}

	badDelete := syncplayRequest(t, router, http.MethodDelete, "/api/v1/syncplay/rooms/"+roomID, `{"host_key":"wrong"}`)
	if badDelete.Code != http.StatusForbidden {
		t.Fatalf("delete wrong key status = %d, want 403", badDelete.Code)
	}
	delRec := syncplayRequest(t, router, http.MethodDelete, "/api/v1/syncplay/rooms/"+roomID, `{"host_key":"`+created.HostKey+`"}`)
	if delRec.Code != http.StatusOK || !strings.Contains(delRec.Body.String(), `"deleted":true`) {
		t.Fatalf("delete = %d %s", delRec.Code, delRec.Body.String())
	}
	afterRec := syncplayRequest(t, router, http.MethodGet, "/api/v1/syncplay/rooms/"+roomID, "")
	if afterRec.Code != http.StatusNotFound {
		t.Fatalf("get deleted status = %d, want 404", afterRec.Code)
	}
}

func TestSyncPlayValidation(t *testing.T) {
	svc := syncplay.New(syncplay.Options{})
	router := newSyncPlayTestRouter(svc)

	badID := syncplayRequest(t, router, http.MethodGet, "/api/v1/syncplay/rooms/abc", "")
	if badID.Code != http.StatusBadRequest {
		t.Fatalf("lowercase/short id status = %d, want 400", badID.Code)
	}
	unknown := syncplayRequest(t, router, http.MethodGet, "/api/v1/syncplay/rooms/ZZZZZZ", "")
	if unknown.Code != http.StatusNotFound {
		t.Fatalf("unknown room status = %d, want 404", unknown.Code)
	}
	if !strings.Contains(unknown.Body.String(), "не найдена") {
		t.Fatalf("expected Russian not-found message: %s", unknown.Body.String())
	}

	createRec := syncplayRequest(t, router, http.MethodPost, "/api/v1/syncplay/rooms", "")
	if createRec.Code != http.StatusOK {
		t.Fatalf("empty create body status = %d, want 200", createRec.Code)
	}
	var created struct {
		Room    syncplay.Room `json:"room"`
		HostKey string        `json:"host_key"`
	}
	_ = json.Unmarshal(createRec.Body.Bytes(), &created)

	malformed := syncplayRequest(t, router, http.MethodPost, "/api/v1/syncplay/rooms/"+created.Room.ID+"/state", `{`)
	if malformed.Code != http.StatusBadRequest {
		t.Fatalf("malformed state body status = %d, want 400", malformed.Code)
	}
	missingKey := syncplayRequest(t, router, http.MethodPost, "/api/v1/syncplay/rooms/"+created.Room.ID+"/state",
		`{"position_ms":1,"is_playing":false}`)
	if missingKey.Code != http.StatusBadRequest {
		t.Fatalf("missing host key status = %d, want 400", missingKey.Code)
	}
	badUpdate := syncplayRequest(t, router, http.MethodPost, "/api/v1/syncplay/rooms/"+created.Room.ID+"/state",
		`{"host_key":"`+created.HostKey+`","position_ms":-5,"is_playing":false,"action":"seek"}`)
	if badUpdate.Code != http.StatusBadRequest {
		t.Fatalf("negative position status = %d, want 400", badUpdate.Code)
	}
	big := `{"host_key":"` + created.HostKey + `","position_ms":10,"is_playing":false,"media_title":"` + strings.Repeat("x", maxJSONBodyBytes+64) + `"}`
	tooBig := syncplayRequest(t, router, http.MethodPost, "/api/v1/syncplay/rooms/"+created.Room.ID+"/state", big)
	if tooBig.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("oversized body status = %d, want 413", tooBig.Code)
	}
}
