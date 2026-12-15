package web

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/AllForOne7/BlackTrail/internal/sweep"
	"github.com/AllForOne7/BlackTrail/internal/web/views"
)

// Sweeper is what the page of the file storage needs from the sweep.
type Sweeper interface {
	RunAs(ctx context.Context, a sweep.Actor, m sweep.Mode) (sweep.Report, error)
	VerifyAs(ctx context.Context, a sweep.Actor) (sweep.VerifyReport, error)
	MinAge() time.Duration
}

func sweepActor(r *http.Request) sweep.Actor {
	id := identity(r)
	return sweep.Actor{ID: id.ID, Handle: id.Handle, Role: id.Role}
}

func (s *server) showStorage(w http.ResponseWriter, r *http.Request, status int, mod func(p views.Page, v *views.AdminStorage)) {
	p := s.adminPage(r, "/admin/files/storage")
	v := views.AdminStorage{MinAge: int(s.Sweep.MinAge().Hours())}
	if mod != nil {
		mod(p, &v)
	}
	w.Header().Set("Cache-Control", "no-store")
	s.render(w, r, status, views.AdminStoragePage(p, v))
}

func (s *server) adminStorage(w http.ResponseWriter, r *http.Request) {
	if s.Sweep == nil {
		s.notFound(w, r)
		return
	}
	s.showStorage(w, r, http.StatusOK, nil)
}

// adminStorageRun checks the storage, removes what is confirmed to be an
// orphan, or checks that every record has its file. The checking runs on the
// request: the sweep is short, and the result is the answer.
func (s *server) adminStorageRun(w http.ResponseWriter, r *http.Request) {
	if s.Sweep == nil {
		s.notFound(w, r)
		return
	}
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	a := sweepActor(r)
	action := r.PostFormValue("action")
	switch action {
	case "check", "clean":
		rep, err := s.Sweep.RunAs(r.Context(), a, sweep.Mode{Delete: action == "clean"})
		if err != nil {
			s.storageFail(w, r, err)
			return
		}
		s.showStorage(w, r, http.StatusOK, func(p views.Page, v *views.AdminStorage) {
			v.Ran, v.Busy, v.Refused = action, rep.Busy, rep.Refused != ""
			v.Scanned, v.Referenced, v.Young, v.Foreign = rep.Scanned, rep.Referenced, rep.Young, rep.Foreign
			v.Orphans, v.OrphanSize, v.StaleTemp = rep.Orphans, humanSize(p, rep.OrphanSize), rep.StaleTemp
			v.Removed, v.RemovedSize, v.Failed = rep.Removed, humanSize(p, rep.RemovedSize), rep.Failed
			for _, o := range rep.Listed {
				v.Listed = append(v.Listed, views.StorageFile{Name: o.Name, Size: humanSize(p, o.Size), Date: stamp(o.ModTime), Temp: o.Temp})
			}
			v.More = rep.Orphans - len(rep.Listed)
		})
	case "verify":
		rep, err := s.Sweep.VerifyAs(r.Context(), a)
		if err != nil {
			s.storageFail(w, r, err)
			return
		}
		s.showStorage(w, r, http.StatusOK, func(p views.Page, v *views.AdminStorage) {
			v.Ran, v.Checked, v.Problems = "verify", rep.Checked, rep.Count
			for _, m := range rep.Missing {
				v.Missing = append(v.Missing, views.StorageProblem{Kind: m.Kind, ID: m.ID, Reason: "ed.storage.reason." + reasonKey(m.Reason)})
			}
			v.More = rep.Count - len(rep.Missing)
		})
	default:
		http.Error(w, "bad request", http.StatusBadRequest)
	}
}

func reasonKey(reason string) string {
	if reason == "missing" {
		return "missing"
	}
	return "notplain"
}

func (s *server) storageFail(w http.ResponseWriter, r *http.Request, err error) {
	if errors.Is(err, sweep.ErrNotFound) {
		s.notFound(w, r)
		return
	}
	s.Log.Error("sweeping the storage", "error", err, "request", requestID(r))
	s.render(w, r, http.StatusInternalServerError, views.Message(s.page(r), "error.server.title", "error.server.text", requestID(r)))
}
