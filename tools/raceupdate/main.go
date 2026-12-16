package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"sort"
	"strings"
	"sync"
	"time"
)

type loginResp struct {
	Token string `json:"token"`
}

type libraryEntry struct {
	UserID         int64  `json:"user_id"`
	MangaID        string `json:"manga_id"`
	Status         string `json:"status"`
	CurrentChapter int    `json:"current_chapter"`
	Version        int    `json:"version"`
}

type libraryListResp struct {
	Items []libraryEntry `json:"items"`
}

type mangaResp struct {
	ID            string `json:"id"`
	TotalChapters int    `json:"total_chapters"`
}

type progressEvent struct {
	Type    string `json:"type"`
	MangaID string `json:"manga_id"`
	Chapter int    `json:"chapter"`
	Version int    `json:"version"`
}

func main() {
	httpURL := flag.String("http", "http://localhost:8080", "backend HTTP base URL")
	tcpAddr := flag.String("tcp", "localhost:9090", "backend TCP progress hub address")
	user := flag.String("user", "alice", "username")
	pass := flag.String("pass", "", "password")
	workers := flag.Int("workers", 20, "concurrent PUT workers per round")
	rounds := flag.Int("rounds", 3, "number of rounds")
	flag.Parse()

	if *pass == "" {
		fmt.Fprintln(os.Stderr, "FAIL: -pass is required")
		os.Exit(1)
	}

	client := &http.Client{
		Timeout: 10 * time.Second,
		Transport: &http.Transport{
			MaxIdleConnsPerHost: *workers * 2,
		},
	}

	token, err := login(client, *httpURL, *user, *pass)
	if err != nil {
		fmt.Fprintf(os.Stderr, "FAIL: login: %v\n", err)
		os.Exit(1)
	}

	entry, err := firstLibraryEntry(client, *httpURL, token)
	if err != nil {
		fmt.Fprintf(os.Stderr, "FAIL: GET /api/library: %v\n", err)
		os.Exit(1)
	}
	manga, err := getManga(client, *httpURL, token, entry.MangaID)
	if err != nil {
		fmt.Fprintf(os.Stderr, "FAIL: GET /api/manga/%s: %v\n", entry.MangaID, err)
		os.Exit(1)
	}
	if manga.TotalChapters < *workers {
		fmt.Fprintf(os.Stderr, "WARN: manga %s has total_chapters=%d < workers=%d; chapters will wrap modulo total_chapters\n",
			manga.ID, manga.TotalChapters, *workers)
	}

	// Open TCP progress listener.
	tcpConn, err := net.DialTimeout("tcp", *tcpAddr, 5*time.Second)
	if err != nil {
		fmt.Fprintf(os.Stderr, "FAIL: dial TCP %s: %v\n", *tcpAddr, err)
		os.Exit(1)
	}
	defer tcpConn.Close()

	authLine, _ := json.Marshal(map[string]string{
		"type":       "auth",
		"token":      token,
		"session_id": "raceupdate-listener",
	})
	if _, err := tcpConn.Write(append(authLine, '\n')); err != nil {
		fmt.Fprintf(os.Stderr, "FAIL: write TCP auth: %v\n", err)
		os.Exit(1)
	}

	reader := bufio.NewReader(tcpConn)
	_ = tcpConn.SetReadDeadline(time.Now().Add(3 * time.Second))
	ack, err := reader.ReadString('\n')
	if err != nil || !strings.Contains(ack, "auth_ok") {
		fmt.Fprintf(os.Stderr, "FAIL: TCP auth ack: err=%v line=%q\n", err, strings.TrimSpace(ack))
		os.Exit(1)
	}
	_ = tcpConn.SetReadDeadline(time.Time{})

	tcpEvents := make(chan progressEvent, (*workers)*(*rounds)*2)
	go func() {
		for {
			line, err := reader.ReadBytes('\n')
			if err != nil {
				return
			}
			var ev progressEvent
			if err := json.Unmarshal(bytes.TrimSpace(line), &ev); err == nil && ev.Type == "progress_updated" {
				tcpEvents <- ev
			}
		}
	}()

	overallPass := true
	for r := 1; r <= *rounds; r++ {
		before, err := firstLibraryEntry(client, *httpURL, token)
		if err != nil {
			fmt.Fprintf(os.Stderr, "FAIL round %d: GET /api/library: %v\n", r, err)
			os.Exit(1)
		}
		startVer := before.Version

		type putResult struct {
			worker int
			chap   int
			status int
			body   string
			entry  libraryEntry
			err    error
		}
		results := make([]putResult, *workers)
		gate := make(chan struct{})
		var wg sync.WaitGroup

		for w := 0; w < *workers; w++ {
			wg.Add(1)
			go func(idx int) {
				defer wg.Done()
				chap := ((r-1)*(*workers) + idx) % max(1, manga.TotalChapters) + 1
				if chap > manga.TotalChapters {
					chap = manga.TotalChapters
				}
				body := fmt.Sprintf(`{"chapter":%d}`, chap)
				<-gate

				req, _ := http.NewRequest(http.MethodPut, *httpURL+"/api/library/"+before.MangaID+"/progress", strings.NewReader(body))
				req.Header.Set("Authorization", "Bearer "+token)
				req.Header.Set("Content-Type", "application/json")
				req.Header.Set("X-Session-ID", fmt.Sprintf("race-r%d-w%d", r, idx))

				resp, err := client.Do(req)
				if err != nil {
					results[idx] = putResult{worker: idx, chap: chap, err: err}
					return
				}
				defer resp.Body.Close()
				raw, _ := io.ReadAll(resp.Body)
				res := putResult{
					worker: idx,
					chap:   chap,
					status: resp.StatusCode,
					body:   strings.TrimSpace(string(raw)),
				}
				if resp.StatusCode == http.StatusOK {
					_ = json.Unmarshal(raw, &res.entry)
				}
				results[idx] = res
			}(w)
		}

		close(gate)
		wg.Wait()

		roundPass := true
		non200 := 0
		versions := make([]int, 0, *workers)
		verToChap := make(map[int]int)
		dups := make(map[int]int)

		for _, res := range results {
			if res.err != nil {
				fmt.Printf("FAIL round %d worker %d: error=%v\n", r, res.worker, res.err)
				non200++
				roundPass = false
				continue
			}
			if res.status != http.StatusOK {
				fmt.Printf("FAIL round %d worker %d: status=%d body=%s\n", r, res.worker, res.status, res.body)
				non200++
				roundPass = false
				continue
			}
			v := res.entry.Version
			versions = append(versions, v)
			if _, ok := verToChap[v]; ok {
				dups[v]++
			}
			verToChap[v] = res.entry.CurrentChapter
		}

		sort.Ints(versions)
		if len(dups) > 0 {
			fmt.Printf("FAIL round %d: duplicate versions=%v (all=%v)\n", r, dups, versions)
			roundPass = false
		}
		if non200 == 0 {
			for i := 0; i < *workers; i++ {
				want := startVer + 1 + i
				if i >= len(versions) || versions[i] != want {
					fmt.Printf("FAIL round %d: non-contiguous versions, want %d..%d got %v\n", r, startVer+1, startVer+*workers, versions)
					roundPass = false
					break
				}
			}
		}

		after, err := firstLibraryEntry(client, *httpURL, token)
		if err != nil {
			fmt.Fprintf(os.Stderr, "FAIL round %d: post GET /api/library: %v\n", r, err)
			os.Exit(1)
		}
		wantFinalVer := startVer + *workers
		if after.Version != wantFinalVer {
			fmt.Printf("FAIL round %d: stored version=%d, want %d\n", r, after.Version, wantFinalVer)
			roundPass = false
		}
		if wantChap, ok := verToChap[wantFinalVer]; ok && after.CurrentChapter != wantChap {
			fmt.Printf("FAIL round %d: stored chapter=%d, want %d (chapter of v%d)\n", r, after.CurrentChapter, wantChap, wantFinalVer)
			roundPass = false
		}

		// Drain TCP events for this round.
		var got []progressEvent
		deadline := time.After(2 * time.Second)
		for len(got) < *workers {
			select {
			case ev := <-tcpEvents:
				got = append(got, ev)
			case <-deadline:
				goto drained
			}
		}
	drained:
		if len(got) != *workers {
			fmt.Printf("FAIL round %d: TCP received %d events, want %d\n", r, len(got), *workers)
			roundPass = false
		}

		localVer := startVer
		localChap := before.CurrentChapter
		outOfOrder := false
		prev := 0
		for _, ev := range got {
			if prev != 0 && ev.Version < prev {
				outOfOrder = true
			}
			prev = ev.Version
			if ev.Version <= localVer {
				continue
			}
			localVer = ev.Version
			localChap = ev.Chapter
		}
		if outOfOrder {
			fmt.Printf("INFO round %d: TCP events arrived out of order (expected)\n", r)
		}
		if localVer != after.Version || localChap != after.CurrentChapter {
			fmt.Printf("FAIL round %d: TCP convergence local=(v%d,ch%d) != DB=(v%d,ch%d)\n",
				r, localVer, localChap, after.Version, after.CurrentChapter)
			roundPass = false
		}

		if roundPass {
			fmt.Printf("PASS round %d: %d PUTs -> v%d..v%d, DB=(v%d,ch%d), TCP converged\n",
				r, *workers, startVer+1, wantFinalVer, after.Version, after.CurrentChapter)
		} else {
			overallPass = false
		}
	}

	if !overallPass {
		fmt.Println("OVERALL: FAIL")
		os.Exit(1)
	}
	fmt.Println("OVERALL: PASS")
}

func login(c *http.Client, baseURL, user, pass string) (string, error) {
	body, _ := json.Marshal(map[string]string{"username": user, "password": pass})
	resp, err := c.Post(baseURL+"/api/auth/login", "application/json", bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		raw, _ := io.ReadAll(resp.Body)
		return "", fmt.Errorf("status=%d body=%s", resp.StatusCode, strings.TrimSpace(string(raw)))
	}
	var lr loginResp
	if err := json.NewDecoder(resp.Body).Decode(&lr); err != nil {
		return "", err
	}
	if lr.Token == "" {
		return "", fmt.Errorf("empty token")
	}
	return lr.Token, nil
}

func firstLibraryEntry(c *http.Client, baseURL, token string) (libraryEntry, error) {
	req, _ := http.NewRequest(http.MethodGet, baseURL+"/api/library", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := c.Do(req)
	if err != nil {
		return libraryEntry{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		raw, _ := io.ReadAll(resp.Body)
		return libraryEntry{}, fmt.Errorf("status=%d body=%s", resp.StatusCode, strings.TrimSpace(string(raw)))
	}
	var out libraryListResp
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return libraryEntry{}, err
	}
	if len(out.Items) == 0 {
		return libraryEntry{}, fmt.Errorf("library is empty; add at least one manga first")
	}
	return out.Items[0], nil
}

func getManga(c *http.Client, baseURL, token, id string) (mangaResp, error) {
	req, _ := http.NewRequest(http.MethodGet, baseURL+"/api/manga/"+id, nil)
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := c.Do(req)
	if err != nil {
		return mangaResp{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		raw, _ := io.ReadAll(resp.Body)
		return mangaResp{}, fmt.Errorf("status=%d body=%s", resp.StatusCode, strings.TrimSpace(string(raw)))
	}
	var m mangaResp
	if err := json.NewDecoder(resp.Body).Decode(&m); err != nil {
		return mangaResp{}, err
	}
	return m, nil
}
