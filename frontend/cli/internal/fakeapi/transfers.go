package fakeapi

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"encoding/json"
	"io"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"wheelmachine/frontend/cli/api"
)

// A link kept: what it moves, which way, and as what.
type keptTransfer struct {
	machine, path, method, archive string
}

// POST /v1/machines/{id}/transfers: a link, as the API makes one - to this server's own /v1/transfers/.
func (s *Server) makeTransfer(w http.ResponseWriter, r *http.Request) {
	m := s.machine(w, r)
	if m == nil {
		return
	}
	var in api.TransferCreate
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		refuse(w, r, Refusal{Status: 400, Code: "invalid_request", Detail: "the body is not JSON"})
		return
	}
	if in.Method != "GET" && in.Method != "PUT" {
		refuse(w, r, Refusal{Status: 400, Code: "invalid_request", Detail: "method is GET, to download, or PUT, to upload"})
		return
	}
	archive := ""
	if in.Archive != nil {
		archive = *in.Archive
	}
	s.mu.Lock()
	if s.transfers == nil {
		s.transfers = map[string]keptTransfer{}
	}
	secret := "wmt_" + strings.Repeat(strconv.Itoa(len(s.transfers)+1), 52)[:52]
	s.transfers[secret] = keptTransfer{machine: m.ID, path: in.Path, method: in.Method, archive: archive}
	now := s.Now()
	s.mu.Unlock()
	life := 900
	if in.ExpiresInS != nil {
		life = *in.ExpiresInS
	}
	out := api.Transfer{Object: "transfer", URL: s.URL + "/v1/transfers/" + secret, Method: in.Method, Machine: m.ID, Path: in.Path,
		Archive: in.Archive, ExpiresAt: now.Add(time.Duration(life) * time.Second).UTC().Format(time.RFC3339)}
	if in.Method == "PUT" {
		most := int64(5 << 30)
		out.MostBytes = &most
	}
	reply(w, 201, out)
}

// GET and PUT /v1/transfers/{secret}: a link used, once, with no key.
func (s *Server) useTransfer(w http.ResponseWriter, r *http.Request) {
	secret := r.PathValue("secret")
	s.mu.Lock()
	t, ok := s.transfers[secret]
	if ok && t.method == r.Method {
		delete(s.transfers, secret)
	}
	s.mu.Unlock()
	if !ok || t.method != r.Method {
		refuse(w, r, Refusal{Status: 404, Code: "not_found", Detail: "no such link: a link works once, for a short while - ask for another"})
		return
	}
	if t.method == "GET" {
		s.sendFile(w, r, t.machine, t.path, t.archive)
		return
	}
	s.takeFile(w, r, t.machine, t.path, t.archive)
}

// A machine's file, or a folder of it as an archive, as the files route answers it.
func (s *Server) sendFile(w http.ResponseWriter, r *http.Request, machine, p, archive string) {
	if archive != "" {
		b, ok := s.packFolder(machine, p, archive)
		if !ok {
			refuse(w, r, Refusal{Status: 404, Code: "not_found", Detail: "no such folder: " + p})
			return
		}
		w.Header().Set("Content-Type", "application/x-tar")
		if archive == "tar.gz" {
			w.Header().Set("Content-Type", "application/gzip")
		}
		w.Header().Set("Content-Length", strconv.Itoa(len(b)))
		w.WriteHeader(200)
		_, _ = w.Write(b)
		return
	}
	s.mu.Lock()
	b, found := s.files[machine+" "+p]
	s.mu.Unlock()
	if !found {
		refuse(w, r, Refusal{Status: 404, Code: "not_found", Detail: "no such file: " + p})
		return
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Length", strconv.Itoa(len(b)))
	w.WriteHeader(200)
	_, _ = w.Write(b)
}

// A file written to a machine, or an archive unpacked into a folder of it, as the files route takes it.
func (s *Server) takeFile(w http.ResponseWriter, r *http.Request, machine, p, archive string) {
	if r.ContentLength < 0 {
		refuse(w, r, Refusal{Status: 411, Code: "invalid_request", Detail: "say how long the file is (Content-Length)"})
		return
	}
	b, err := io.ReadAll(r.Body)
	if err != nil {
		refuse(w, r, Refusal{Status: 400, Code: "invalid_request", Detail: "the file could not be read"})
		return
	}
	if archive == "" {
		s.mu.Lock()
		s.files[machine+" "+p] = b
		s.mu.Unlock()
		w.WriteHeader(204)
		return
	}
	files, ok := unpack(b)
	if !ok {
		refuse(w, r, Refusal{Status: 400, Code: "invalid_request", Detail: "the archive could not be unpacked whole: send a tar or a tar.gz"})
		return
	}
	s.mu.Lock()
	for name, body := range files {
		s.files[machine+" "+strings.TrimSuffix(p, "/")+"/"+name] = body
	}
	s.mu.Unlock()
	w.WriteHeader(204)
}

// The files under a folder of a machine - every file kept whose path is below it - as one archive; false for none.
func (s *Server) packFolder(machine, p, archive string) ([]byte, bool) {
	prefix := machine + " " + strings.TrimSuffix(p, "/") + "/"
	s.mu.Lock()
	var names []string
	held := map[string][]byte{}
	for k, b := range s.files {
		if strings.HasPrefix(k, prefix) {
			name := strings.TrimPrefix(k, prefix)
			names = append(names, name)
			held[name] = b
		}
	}
	s.mu.Unlock()
	if len(names) == 0 {
		return nil, false
	}
	sort.Strings(names)
	var out bytes.Buffer
	var sink io.Writer = &out
	var z *gzip.Writer
	if archive == "tar.gz" {
		z = gzip.NewWriter(&out)
		sink = z
	}
	tw := tar.NewWriter(sink)
	for _, name := range names {
		_ = tw.WriteHeader(&tar.Header{Name: "./" + name, Mode: 0o644, Size: int64(len(held[name])), Typeflag: tar.TypeReg})
		_, _ = tw.Write(held[name])
	}
	_ = tw.Close()
	if z != nil {
		_ = z.Close()
	}
	return out.Bytes(), true
}

// An archive's regular files, by their names below its folder; false for one that is no tar or tar.gz.
func unpack(b []byte) (map[string][]byte, bool) {
	var rd io.Reader = bytes.NewReader(b)
	if len(b) > 2 && b[0] == 0x1f && b[1] == 0x8b {
		z, err := gzip.NewReader(rd)
		if err != nil {
			return nil, false
		}
		rd = z
	}
	tr := tar.NewReader(rd)
	out := map[string][]byte{}
	for {
		h, err := tr.Next()
		if err == io.EOF {
			return out, len(out) > 0 || len(b) > 0
		}
		if err != nil {
			return nil, false
		}
		if h.Typeflag != tar.TypeReg {
			continue
		}
		name := strings.TrimPrefix(h.Name, "./")
		if name == "" || strings.HasPrefix(name, "/") || strings.Contains("/"+name+"/", "/../") {
			return nil, false
		}
		body, err := io.ReadAll(tr)
		if err != nil {
			return nil, false
		}
		out[name] = body
	}
}

// A job as the fake keeps it: it runs for JobReads reads of it, its log a line longer at each, then ends with JobExit.
type keptJob struct {
	job   api.Job
	log   string
	reads int
}

// POST /v1/machines/{id}/jobs: a job begun, running.
func (s *Server) startJob(w http.ResponseWriter, r *http.Request) {
	m := s.machine(w, r)
	if m == nil {
		return
	}
	var in api.JobStart
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		refuse(w, r, Refusal{Status: 400, Code: "invalid_request", Detail: "the body is not JSON"})
		return
	}
	cmd := in.Command
	switch {
	case len(in.Command) > 0 && in.Shell != nil:
		refuse(w, r, Refusal{Status: 400, Code: "invalid_request", Detail: "give `command` or `shell`, not both"})
		return
	case in.Shell != nil:
		cmd = []string{"/bin/sh", "-lc", *in.Shell}
	case len(cmd) == 0:
		refuse(w, r, Refusal{Status: 400, Code: "invalid_request", Detail: "say what to run"})
		return
	}
	s.mu.Lock()
	if s.jobs == nil {
		s.jobs = map[string]*keptJob{}
	}
	j := &keptJob{job: api.Job{Object: "job", ID: s.newID("job_"), Machine: m.ID, Command: cmd, State: "running", StartedAt: s.Now().UTC().Format(time.RFC3339)}}
	s.jobs[j.job.ID] = j
	s.jobOrder = append([]string{j.job.ID}, s.jobOrder...)
	out := j.job
	s.mu.Unlock()
	reply(w, 201, out)
}

// GET /v1/machines/{id}/jobs: the machine's jobs, the newest first.
func (s *Server) listJobs(w http.ResponseWriter, r *http.Request) {
	m := s.machine(w, r)
	if m == nil {
		return
	}
	s.mu.Lock()
	out := []api.Job{}
	for _, id := range s.jobOrder {
		if j := s.jobs[id]; j.job.Machine == m.ID {
			out = append(out, j.job)
		}
	}
	s.mu.Unlock()
	reply(w, 200, map[string]any{"object": "list", "data": out})
}

// GET /v1/machines/{id}/jobs/{job}: how it stands, and its log from offset - a line longer at each read while it runs.
func (s *Server) getJob(w http.ResponseWriter, r *http.Request) {
	m := s.machine(w, r)
	if m == nil {
		return
	}
	s.mu.Lock()
	j, ok := s.jobs[r.PathValue("job")]
	if !ok || j.job.Machine != m.ID {
		s.mu.Unlock()
		refuse(w, r, Refusal{Status: 404, Code: "not_found", Detail: "no such job"})
		return
	}
	if j.job.State == "running" {
		j.reads++
		j.log += "line " + strconv.Itoa(j.reads) + "\n"
		// (a read that waits - wait_s - is answered when the job ends, which here is at once)
		if j.reads >= max(s.JobReads, 1) || r.URL.Query().Get("wait_s") != "" {
			code := s.JobExit
			ended := s.Now().UTC().Format(time.RFC3339)
			j.job.State, j.job.ExitCode, j.job.EndedAt = "exited", &code, &ended
		}
	}
	j.job.LogBytes = int64(len(j.log))
	offset, _ := strconv.ParseInt(r.URL.Query().Get("offset"), 10, 64)
	if offset < 0 {
		offset = max(0, int64(len(j.log))+offset)
	}
	offset = min(offset, int64(len(j.log)))
	most := len(j.log)
	if n, err := strconv.Atoi(r.URL.Query().Get("max_bytes")); err == nil && n > 0 {
		most = n
	}
	part := j.log[offset:min(int64(len(j.log)), offset+int64(most))]
	out := api.JobLog{Job: j.job, Log: part, Offset: offset, NextOffset: offset + int64(len(part))}
	s.mu.Unlock()
	reply(w, 200, out)
}

// POST /v1/machines/{id}/jobs/{job}/stop: stopped, as a job that ends at TERM does.
func (s *Server) stopJob(w http.ResponseWriter, r *http.Request) {
	m := s.machine(w, r)
	if m == nil {
		return
	}
	s.mu.Lock()
	j, ok := s.jobs[r.PathValue("job")]
	if !ok || j.job.Machine != m.ID {
		s.mu.Unlock()
		refuse(w, r, Refusal{Status: 404, Code: "not_found", Detail: "no such job"})
		return
	}
	if j.job.State == "running" {
		code := 143
		ended := s.Now().UTC().Format(time.RFC3339)
		j.job.State, j.job.ExitCode, j.job.EndedAt = "stopped", &code, &ended
	}
	out := j.job
	s.mu.Unlock()
	reply(w, 200, out)
}
