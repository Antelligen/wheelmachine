package fakeapi

import (
	"net/http"
	"strings"
	"time"

	"wheelmachine/frontend/cli/api"
)

// A deployment's disk, as the API keeps one: asked for as it is made, read, added or changed - at /data, of 5 GB, but for what is
// said - and removed only with its deployment's name; a deployment with one, a project with one, and a removal of one waiting for
// Deploy confirmed by name too, in the API's words. What one holds is what DiskHolds last said, for the disks there were then.

const (
	diskPathDefault = "/data"
	diskSizeDefault = 5
	diskSizeMost    = 10
	diskNone        = "It has no disk."
	diskPathRule    = "A disk's path is a folder of its own, as /data: absolute, not /, with no . or .. in it, not where its app's own " +
		"files are kept, and not in a folder the system keeps (/proc, /sys, /dev, /run, /var/run, /var/lock, /etc, /usr, /bin, /sbin, /lib, " +
		"/lib32, /lib64, /libx32, /boot, /root, /tmp, /var/tmp)."
	diskSizeRule = "A disk's size_gb is a whole number of GB from 1 to 10: it is kept within the space of its service."
	diskConfirm  = "Removing its disk deletes every file on it. To remove it, say the service's name in confirm."
	diskDeleting = "It has a disk: deleting it deletes every file on its disk. To delete it, say its name in confirm."
	diskRemoving = "It has a disk: removing it deletes every file on its disk at the next Deploy. To remove it, say its name in confirm."
	disksProject = "A service of it has a disk: deleting it deletes every file on its disks. To delete it, say the project's name in confirm."
)

// The folders a disk may not be at, nor under, as the API refuses them: those the system keeps.
var diskNotAt = []string{"/proc", "/sys", "/dev", "/run", "/etc", "/usr", "/bin", "/sbin", "/lib", "/lib32", "/lib64", "/libx32",
	"/boot", "/root", "/tmp", "/var/tmp", "/var/run", "/var/lock"}

// A service's disk's route, and what an agent's call to change it or remove it, while Holds, is said to do.
const diskRoute = "/v1/deploy/projects/{deploy_project_id}/services/{deployment_id}/disk"

func init() {
	deployHeld["PUT "+diskRoute] = struct{ rule, what string }{api.DeployRuleProd, "Add or change the disk of "}
	// (its removal meets the rule on deleting for good, as every file on it goes, as the API holds it - deploy_disk.go)
	deployHeld["DELETE "+diskRoute] = struct{ rule, what string }{api.DeployRuleDelete, "Remove the disk of %s, deleting every file on it"}
}

// The disk a deployment is made with: none where none is asked for. A refusal where what is asked may not be.
func diskAsked(ask *api.DeployDiskChange, was *api.DeployDisk, now time.Time) (*api.DeployDisk, *Refusal) {
	k := api.DeployDisk{Object: "deploy_disk", Path: diskPathDefault, SizeGB: diskSizeDefault, Applied: true, CreatedAt: now}
	if was != nil {
		k = *was
	}
	if ask.Path != nil {
		p := diskPathOf(*ask.Path)
		if p == "" {
			return nil, &Refusal{Status: 400, Code: "invalid_request", Detail: diskPathRule}
		}
		k.Path = p
	}
	if ask.SizeGB != nil {
		if *ask.SizeGB < 1 || *ask.SizeGB > diskSizeMost {
			return nil, &Refusal{Status: 400, Code: "invalid_request", Detail: diskSizeRule}
		}
		k.SizeGB = *ask.SizeGB
	}
	diskFull(&k)
	return &k, nil
}

// A disk's path as the API keeps it - the path asked for, but for a / at its end - or "" where a disk may not be there.
func diskPathOf(raw string) string {
	p := raw
	if len(p) > 1 && strings.HasSuffix(p, "/") {
		p = p[:len(p)-1]
	}
	if len(p) < 2 || len(p) > 200 || p[0] != '/' {
		return ""
	}
	for _, part := range strings.Split(p[1:], "/") {
		if part == "" || part == "." || part == ".." || strings.Trim(part, "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789._-") != "" {
			return ""
		}
	}
	for _, not := range diskNotAt {
		if p == not || strings.HasPrefix(p, not+"/") {
			return ""
		}
	}
	return p
}

// Whether a disk holds more than its size, as the API says it: in GB of 1,000,000,000 bytes, once it was measured.
func diskFull(k *api.DeployDisk) {
	k.Full = k.UsedBytes != nil && *k.UsedBytes > int64(k.SizeGB)*1_000_000_000
}

// The service a disk's route names, of the project it names, or nil once it is answered. The caller holds s.mu.
func (s *Server) diskService(w http.ResponseWriter, r *http.Request) *api.Deployment {
	d := s.deploymentAt(w, r)
	if d != nil && text(d.DeployProject) != r.PathValue("deploy_project_id") {
		refuse(w, r, Refusal{Status: 404, Code: "not_found", Detail: "no such deployment"})
		return nil
	}
	return d
}

func (s *Server) getDeployDisk(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	d := s.diskService(w, r)
	switch {
	case d == nil:
	case d.Disk == nil:
		refuse(w, r, Refusal{Status: 404, Code: "not_found", Detail: diskNone})
	default:
		reply(w, 200, d.Disk)
	}
}

func (s *Server) putDeployDisk(w http.ResponseWriter, r *http.Request) {
	var in api.DeployDiskChange
	if !decode(w, r, &in, true) {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	d := s.diskService(w, r)
	if d == nil {
		return
	}
	k, no := diskAsked(&in, d.Disk, s.Now().UTC())
	if no != nil {
		refuse(w, r, *no)
		return
	}
	status := 200
	if d.Disk == nil {
		status = 201
	}
	d.Disk = k
	reply(w, status, k)
}

func (s *Server) removeDeployDisk(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	d := s.diskService(w, r)
	switch {
	case d == nil:
	case d.Disk == nil:
		refuse(w, r, Refusal{Status: 404, Code: "not_found", Detail: diskNone})
	case r.URL.Query().Get("confirm") != d.Name:
		refuse(w, r, Refusal{Status: 400, Code: "invalid_request", Detail: diskConfirm})
	default:
		k := *d.Disk
		d.Disk = nil
		reply(w, 200, k)
	}
}

// Whether a deletion of a deployment with a disk is confirmed by its name: refused here where it is not. The caller holds s.mu.
func diskDeleteConfirmed(w http.ResponseWriter, r *http.Request, d *api.Deployment, words string) bool {
	if d.Disk != nil && r.URL.Query().Get("confirm") != d.Name {
		refuse(w, r, Refusal{Status: 400, Code: "invalid_request", Detail: words})
		return false
	}
	return true
}

// DiskHolds measures every deployment's disk there is now as holding this many bytes, as the API measures them in time: a disk
// added after it is not measured yet.
func (s *Server) DiskHolds(bytes int64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	at := s.Now().UTC()
	for _, d := range s.Deploy.list {
		if d.Disk != nil {
			used := bytes
			d.Disk.UsedBytes, d.Disk.MeasuredAt = &used, &at
			diskFull(d.Disk)
		}
	}
}
