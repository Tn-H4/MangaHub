package backend_test

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"google.golang.org/grpc"

	"mangahub/gen/catalogpb"
	"mangahub/internal/backend"
	"mangahub/internal/backend/catalogclient"
	backenddb "mangahub/internal/backend/db"
	"mangahub/internal/backend/model"
	"mangahub/internal/backend/repository"
	"mangahub/internal/backend/service"
	"mangahub/internal/backend/tcp"
	"mangahub/internal/backend/udp"
	"mangahub/internal/backend/ws"
	"mangahub/internal/catalog"
	catalogdb "mangahub/internal/catalog/db"
)

type tcpProgressEvent struct {
	Type    string `json:"type"`
	MangaID string `json:"manga_id"`
	Chapter int    `json:"chapter"`
	Version int    `json:"version"`
}

// TestConcurrentProgressUpdateAndTCPSync follows TASK_RACE_CONCURRENCY_TEST.md
// sections 1-3: fires concurrent PUT /api/library/:mangaId/progress requests
// with distinct chapters and X-Session-ID headers across multiple rounds,
// verifying HTTP 200s, unique contiguous versions, DB convergence, and TCP sync
// convergence (ignoring version <= local).
func TestConcurrentProgressUpdateAndTCPSync(t *testing.T) {
	tmpDir := t.TempDir()

	// Start catalog gRPC server.
	grpcLis, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen grpc: %v", err)
	}
	catRepo, err := catalogdb.Open(filepath.Join(tmpDir, "catalog.db"))
	if err != nil {
		t.Fatalf("open catalog db: %v", err)
	}
	t.Cleanup(func() { _ = catRepo.Close() })

	if err := catRepo.InsertMany(context.Background(), []catalogdb.MangaRecord{
		{
			ID:            "one-piece",
			Title:         "One Piece",
			Author:        "Eiichiro Oda",
			Genres:        []string{"Action", "Adventure"},
			Status:        "ongoing",
			TotalChapters: 1000,
			Description:   "Pirate adventure",
		},
	}); err != nil {
		t.Fatalf("seed catalog: %v", err)
	}

	grpcSrv := grpc.NewServer()
	catalogpb.RegisterCatalogServiceServer(grpcSrv, catalog.NewServer(catRepo))
	go func() { _ = grpcSrv.Serve(grpcLis) }()
	t.Cleanup(func() { grpcSrv.Stop() })

	// Open backend DB via production Open().
	sqlDB, err := backenddb.Open(filepath.Join(tmpDir, "backend.db"))
	if err != nil {
		t.Fatalf("open backend db: %v", err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })

	catClient, err := catalogclient.Dial(grpcLis.Addr().String())
	if err != nil {
		t.Fatalf("dial catalog: %v", err)
	}
	t.Cleanup(func() { _ = catClient.Close() })

	userRepo := repository.NewUserRepo(sqlDB)
	libraryRepo := repository.NewLibraryRepo(sqlDB)
	authSvc := service.NewAuthService(userRepo, "test-secret")

	// Start TCP progress hub on an ephemeral port.
	tcpHub := tcp.NewHub(authSvc)
	tcpProbe, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("reserve tcp port: %v", err)
	}
	tcpAddr := tcpProbe.Addr().String()
	_ = tcpProbe.Close()

	go func() {
		_ = tcpHub.ListenAndServe(tcpAddr)
	}()

	librarySvc := service.NewLibraryService(libraryRepo, catClient, tcpHub)
	wsHub := ws.NewHub()
	go wsHub.Run()

	router := backend.NewRouter(backend.RouterDeps{
		AuthService:     authSvc,
		LibraryService:  librarySvc,
		CatalogClient:   catClient,
		MangaCache:      service.NoopMangaCache{},
		ReleaseNotifier: service.NoopReleaseNotifier{},
		WSHub:           wsHub,
	})
	httpSrv := httptest.NewServer(router)
	t.Cleanup(httpSrv.Close)

	// Register alice, login, and add manga to her library.
	token := registerAndLogin(t, router, "alice", "secret123")
	addReq, _ := http.NewRequest(http.MethodPost, httpSrv.URL+"/api/library", strings.NewReader(`{"manga_id":"one-piece","status":"reading"}`))
	addReq.Header.Set("Authorization", "Bearer "+token)
	addReq.Header.Set("Content-Type", "application/json")
	addResp, err := http.DefaultClient.Do(addReq)
	if err != nil {
		t.Fatalf("add library request failed: %v", err)
	}
	addResp.Body.Close()
	if addResp.StatusCode != http.StatusCreated {
		t.Fatalf("expected 201 adding to library, got %d", addResp.StatusCode)
	}

	// Dial and authenticate TCP sync listener (after login so we don't hit the 5s auth deadline).
	var tcpConn net.Conn
	for i := 0; i < 50; i++ {
		tcpConn, err = net.DialTimeout("tcp", tcpAddr, 200*time.Millisecond)
		if err == nil {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if err != nil {
		t.Fatalf("dial tcp hub %s: %v", tcpAddr, err)
	}
	t.Cleanup(func() { _ = tcpConn.Close() })

	// Authenticate TCP sync listener.
	authLine, _ := json.Marshal(map[string]string{
		"type":       "auth",
		"token":      token,
		"session_id": "race-listener",
	})
	if _, err := tcpConn.Write(append(authLine, '\n')); err != nil {
		t.Fatalf("write tcp auth: %v", err)
	}
	reader := bufio.NewReader(tcpConn)
	_ = tcpConn.SetReadDeadline(time.Now().Add(3 * time.Second))
	ackLine, err := reader.ReadString('\n')
	if err != nil {
		t.Fatalf("read tcp auth ack: %v", err)
	}
	if !strings.Contains(ackLine, "auth_ok") {
		t.Fatalf("expected auth_ok, got %s", ackLine)
	}
	_ = tcpConn.SetReadDeadline(time.Time{})

	// Collect TCP events in the background.
	tcpEventsCh := make(chan tcpProgressEvent, 512)
	go func() {
		for {
			line, err := reader.ReadBytes('\n')
			if err != nil {
				return
			}
			var ev tcpProgressEvent
			if err := json.Unmarshal(bytes.TrimSpace(line), &ev); err == nil && ev.Type == "progress_updated" {
				tcpEventsCh <- ev
			}
		}
	}()

	getLibraryEntry := func() model.LibraryEntry {
		t.Helper()
		req, _ := http.NewRequest(http.MethodGet, httpSrv.URL+"/api/library", nil)
		req.Header.Set("Authorization", "Bearer "+token)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("GET /api/library: %v", err)
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("GET /api/library status=%d", resp.StatusCode)
		}
		var out struct {
			Items []model.LibraryEntry `json:"items"`
		}
		if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
			t.Fatalf("decode library: %v", err)
		}
		if len(out.Items) == 0 {
			t.Fatalf("library empty")
		}
		return out.Items[0]
	}

	const (
		workers = 20
		rounds  = 3
	)

	httpClient := &http.Client{
		Timeout: 10 * time.Second,
		Transport: &http.Transport{
			MaxIdleConnsPerHost: workers * 2,
		},
	}

	for round := 1; round <= rounds; round++ {
		before := getLibraryEntry()
		startVer := before.Version

		type putResult struct {
			workerIdx int
			sentChap  int
			status    int
			body      string
			entry     model.LibraryEntry
			err       error
		}

		results := make([]putResult, workers)
		startGate := make(chan struct{})
		var wg sync.WaitGroup

		for w := 0; w < workers; w++ {
			wg.Add(1)
			go func(idx int) {
				defer wg.Done()
				chap := (round-1)*workers + idx + 1
				payload := fmt.Sprintf(`{"chapter":%d}`, chap)
				<-startGate

				req, _ := http.NewRequest(http.MethodPut, httpSrv.URL+"/api/library/"+before.MangaID+"/progress", strings.NewReader(payload))
				req.Header.Set("Authorization", "Bearer "+token)
				req.Header.Set("Content-Type", "application/json")
				req.Header.Set("X-Session-ID", fmt.Sprintf("r%d-w%d", round, idx))

				resp, err := httpClient.Do(req)
				if err != nil {
					results[idx] = putResult{workerIdx: idx, sentChap: chap, err: err}
					return
				}
				defer resp.Body.Close()
				var buf bytes.Buffer
				_, _ = buf.ReadFrom(resp.Body)

				res := putResult{
					workerIdx: idx,
					sentChap:  chap,
					status:    resp.StatusCode,
					body:      strings.TrimSpace(buf.String()),
				}
				if resp.StatusCode == http.StatusOK {
					_ = json.Unmarshal(buf.Bytes(), &res.entry)
				}
				results[idx] = res
			}(w)
		}

		close(startGate)
		wg.Wait()

		// Check 1: all concurrent PUTs return 200 (no 500 / "database is locked").
		non200 := 0
		versions := make([]int, 0, workers)
		versionToSentChap := make(map[int]int)
		versionToRespChap := make(map[int]int)
		duplicateVersions := make(map[int]int)

		for _, r := range results {
			if r.err != nil {
				t.Errorf("round %d worker %d request error: %v", round, r.workerIdx, r.err)
				non200++
				continue
			}
			if r.status != http.StatusOK {
				t.Errorf("round %d worker %d: expected HTTP 200, got %d: %s", round, r.workerIdx, r.status, r.body)
				non200++
				continue
			}
			v := r.entry.Version
			versions = append(versions, v)
			if _, seen := versionToRespChap[v]; seen {
				duplicateVersions[v]++
			}
			versionToRespChap[v] = r.entry.CurrentChapter
			versionToSentChap[v] = r.sentChap
		}

		// Check 2: unique contiguous versions v(start+1)..v(start+N).
		sort.Ints(versions)
		if len(duplicateVersions) > 0 {
			t.Errorf("round %d: duplicate versions returned by concurrent PUTs: %v (all returned versions=%v)", round, duplicateVersions, versions)
		}
		if non200 == 0 {
			for i := 0; i < workers; i++ {
				want := startVer + 1 + i
				if i >= len(versions) || versions[i] != want {
					t.Errorf("round %d: expected contiguous versions %d..%d, got %v", round, startVer+1, startVer+workers, versions)
					break
				}
			}
		}

		// Check 3: stored version = start + N; final chapter = chapter of highest version.
		after := getLibraryEntry()
		wantFinalVer := startVer + workers
		if after.Version != wantFinalVer {
			t.Errorf("round %d: expected stored version=%d, got %d", round, wantFinalVer, after.Version)
		}
		if respChap, ok := versionToRespChap[wantFinalVer]; ok && after.CurrentChapter != respChap {
			t.Errorf("round %d: stored chapter=%d does not match response chapter=%d for highest version %d", round, after.CurrentChapter, respChap, wantFinalVer)
		}

		// Check 4: TCP listener receives N events; applying "ignore version <= local" converges to DB state.
		var received []tcpProgressEvent
		deadline := time.After(2 * time.Second)
		for len(received) < workers {
			select {
			case ev := <-tcpEventsCh:
				received = append(received, ev)
			case <-deadline:
				goto doneDrain
			}
		}
	doneDrain:
		if len(received) != workers {
			t.Errorf("round %d: expected %d TCP events, received %d", round, workers, len(received))
		}

		localVer := startVer
		localChap := before.CurrentChapter
		outOfOrder := false
		prevVer := 0
		for _, ev := range received {
			if prevVer != 0 && ev.Version < prevVer {
				outOfOrder = true
			}
			prevVer = ev.Version
			if ev.Version <= localVer {
				continue
			}
			localVer = ev.Version
			localChap = ev.Chapter
		}
		if outOfOrder {
			t.Logf("INFO round %d: TCP events arrived out of order (expected under concurrency)", round)
		}
		if localVer != after.Version || localChap != after.CurrentChapter {
			t.Errorf("round %d: TCP convergence mismatch: local=(v%d, ch%d) vs DB=(v%d, ch%d)",
				round, localVer, localChap, after.Version, after.CurrentChapter)
		}
	}
}

// TestUDPBroadcasterConcurrency covers TASK_RACE_CONCURRENCY_TEST.md section 5:
// subscribe/unsubscribe in goroutines while NotifyNewChapter runs; one dead
// receiver must not stop delivery to live receivers.
func TestUDPBroadcasterConcurrency(t *testing.T) {
	b := udp.NewBroadcaster()
	if err := b.Bind("127.0.0.1:0"); err != nil {
		t.Fatalf("bind udp broadcaster: %v", err)
	}
	go func() { _ = b.Serve() }()
	t.Cleanup(func() { _ = b.Close() })

	srvAddr, err := net.ResolveUDPAddr("udp", b.Addr())
	if err != nil {
		t.Fatalf("resolve udp addr: %v", err)
	}

	// Create one live receiver and one dead receiver (closed after subscribing).
	liveConn, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.ParseIP("127.0.0.1"), Port: 0})
	if err != nil {
		t.Fatalf("listen live udp: %v", err)
	}
	t.Cleanup(func() { _ = liveConn.Close() })

	deadConn, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.ParseIP("127.0.0.1"), Port: 0})
	if err != nil {
		t.Fatalf("listen dead udp: %v", err)
	}

	subMsg := []byte(`{"type":"subscribe"}`)
	unsubMsg := []byte(`{"type":"unsubscribe"}`)
	_, _ = liveConn.WriteToUDP(subMsg, srvAddr)
	_, _ = deadConn.WriteToUDP(subMsg, srvAddr)
	time.Sleep(50 * time.Millisecond)

	// Kill the dead receiver abruptly (no unsubscribe).
	_ = deadConn.Close()

	// Concurrently subscribe/unsubscribe churners while calling NotifyNewChapter.
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			c, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.ParseIP("127.0.0.1"), Port: 0})
			if err != nil {
				return
			}
			defer c.Close()
			for j := 0; j < 20; j++ {
				_, _ = c.WriteToUDP(subMsg, srvAddr)
				_, _ = c.WriteToUDP(unsubMsg, srvAddr)
			}
		}()
	}

	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func(ch int) {
			defer wg.Done()
			b.NotifyNewChapter("one-piece", ch)
		}(i + 1)
	}
	wg.Wait()

	// Trigger a final notification and confirm liveConn still receives it.
	b.NotifyNewChapter("one-piece", 999)
	_ = liveConn.SetReadDeadline(time.Now().Add(2 * time.Second))
	buf := make([]byte, 2048)
	got999 := false
	for !got999 {
		n, _, err := liveConn.ReadFromUDP(buf)
		if err != nil {
			t.Fatalf("live UDP receiver did not receive chapter 999 after dead receiver closed: %v", err)
		}
		if strings.Contains(string(buf[:n]), `"chapter":999`) {
			got999 = true
		}
	}
}

// TestWSHubConcurrency covers TASK_RACE_CONCURRENCY_TEST.md section 5:
// join/leave/broadcast concurrently; disconnected client is removed and
// remaining clients keep receiving messages.
func TestWSHubConcurrency(t *testing.T) {
	env := setupTestEnv(t, true)
	srv := httptest.NewServer(env.router)
	defer srv.Close()

	tokenA := registerAndLogin(t, env.router, "ws_alice", "secret123")
	tokenB := registerAndLogin(t, env.router, "ws_bob", "secret123")
	wsURL := "ws" + strings.TrimPrefix(srv.URL, "http")

	dial := func(room, token string) (*websocket.Conn, error) {
		h := http.Header{}
		h.Set("Authorization", "Bearer "+token)
		conn, _, err := websocket.DefaultDialer.Dial(wsURL+"/ws?room="+room, h)
		return conn, err
	}

	// Persistent receiver in room-race.
	receiver, err := dial("room-race", tokenA)
	if err != nil {
		t.Fatalf("dial receiver: %v", err)
	}
	defer receiver.Close()

	// Abruptly disconnected client.
	abrupt, err := dial("room-race", tokenB)
	if err != nil {
		t.Fatalf("dial abrupt: %v", err)
	}
	time.Sleep(30 * time.Millisecond)
	_ = abrupt.UnderlyingConn().Close() // abrupt close without WS close frame

	// Concurrent churners joining, sending, and disconnecting.
	var wg sync.WaitGroup
	for i := 0; i < 10; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			c, err := dial("room-race", tokenB)
			if err != nil {
				return
			}
			_ = c.WriteMessage(websocket.TextMessage, []byte(fmt.Sprintf(`{"text":"msg-%d"}`, idx)))
			time.Sleep(10 * time.Millisecond)
			_ = c.Close()
		}(i)
	}
	wg.Wait()

	// Send a final sentinel message from a fresh sender and verify receiver gets it.
	sender, err := dial("room-race", tokenB)
	if err != nil {
		t.Fatalf("dial sender: %v", err)
	}
	defer sender.Close()
	time.Sleep(30 * time.Millisecond)

	if err := sender.WriteMessage(websocket.TextMessage, []byte(`{"text":"sentinel-ok"}`)); err != nil {
		t.Fatalf("write sentinel: %v", err)
	}

	_ = receiver.SetReadDeadline(time.Now().Add(2 * time.Second))
	for {
		_, raw, err := receiver.ReadMessage()
		if err != nil {
			t.Fatalf("receiver did not receive sentinel after concurrent churn: %v", err)
		}
		if strings.Contains(string(raw), "sentinel-ok") {
			return
		}
	}
}

// TestTCPHubConcurrencyAndAbruptDisconnect covers TASK_RACE_CONCURRENCY_TEST.md
// section 5 & 6 for TCP hub: concurrent connects, abrupt disconnects, and
// NotifyProgress calls must not race, crash, or block live clients.
func TestTCPHubConcurrencyAndAbruptDisconnect(t *testing.T) {
	tmpDir := t.TempDir()
	sqlDB, err := backenddb.Open(filepath.Join(tmpDir, "tcp_test.db"))
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })

	userRepo := repository.NewUserRepo(sqlDB)
	authSvc := service.NewAuthService(userRepo, "test-secret")
	user, err := authSvc.Register(context.Background(), "tcp_alice", "secret123")
	if err != nil {
		t.Fatalf("register: %v", err)
	}
	token, err := authSvc.Login(context.Background(), "tcp_alice", "secret123")
	if err != nil {
		t.Fatalf("login: %v", err)
	}

	hub := tcp.NewHub(authSvc)
	probe, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("reserve port: %v", err)
	}
	addr := probe.Addr().String()
	_ = probe.Close()

	go func() { _ = hub.ListenAndServe(addr) }()

	dialAndAuth := func(sessionID string) (net.Conn, *bufio.Reader, error) {
		var c net.Conn
		var err error
		for i := 0; i < 40; i++ {
			c, err = net.DialTimeout("tcp", addr, 200*time.Millisecond)
			if err == nil {
				break
			}
			time.Sleep(15 * time.Millisecond)
		}
		if err != nil {
			return nil, nil, err
		}
		line, _ := json.Marshal(map[string]string{
			"type":       "auth",
			"token":      token,
			"session_id": sessionID,
		})
		if _, err := c.Write(append(line, '\n')); err != nil {
			_ = c.Close()
			return nil, nil, err
		}
		r := bufio.NewReader(c)
		_ = c.SetReadDeadline(time.Now().Add(2 * time.Second))
		if _, err := r.ReadString('\n'); err != nil {
			_ = c.Close()
			return nil, nil, err
		}
		_ = c.SetReadDeadline(time.Time{})
		return c, r, nil
	}

	liveConn, liveReader, err := dialAndAuth("live")
	if err != nil {
		t.Fatalf("dial live: %v", err)
	}
	defer liveConn.Close()

	var wg sync.WaitGroup
	// Churn clients that connect and abruptly close.
	for i := 0; i < 10; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			c, _, err := dialAndAuth(fmt.Sprintf("churn-%d", idx))
			if err != nil {
				return
			}
			time.Sleep(10 * time.Millisecond)
			_ = c.Close()
		}(i)
	}

	// Concurrently push progress events.
	for i := 1; i <= 20; i++ {
		wg.Add(1)
		go func(v int) {
			defer wg.Done()
			hub.NotifyProgress(user.ID, "one-piece", v, v)
		}(i)
	}
	wg.Wait()

	// Final sentinel event must reach liveConn.
	hub.NotifyProgress(user.ID, "one-piece", 777, 777)
	_ = liveConn.SetReadDeadline(time.Now().Add(2 * time.Second))
	for {
		line, err := liveReader.ReadString('\n')
		if err != nil {
			t.Fatalf("live TCP client did not receive sentinel after concurrent churn: %v", err)
		}
		if strings.Contains(line, `"version":777`) {
			return
		}
	}
}
