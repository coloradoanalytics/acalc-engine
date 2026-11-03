package engine

import (
	"fmt"
	"net/http"
	"net/url"
	"strings"
)

func (a *App) adminPost(w http.ResponseWriter, r *http.Request) {
	path := r.URL.Path
	p := strings.Split(strings.Trim(path, "/"), "/")
	f := r.PostForm
	to, notice := path, "Saved."
	var err error
	switch {
	case path == "/engines/detect":
		inventory, detectErr := a.detectEngines(r.Context())
		if detectErr != nil {
			adminJSON(w, http.StatusConflict, object{"notice": detectErr.Error()})
			return
		}
		adminJSON(w, http.StatusOK, inventory)
		return
	case path == "/engines/check":
		// Starts enabled engines so one that cannot load reports its failure.
		a.warmEngineList(r.Context(), a.FoundEngines())
		adminJSON(w, http.StatusOK, object{})
		return
	case path == "/engines/select":
		to = "/engines"
		err = a.selectEngine(strings.TrimSpace(f.Get("name")), f.Get("path"), f.Get("enabled") == "on")
		notice = "Engine version saved."
	case len(p) >= 2 && len(p) <= 3 && p[0] == "engines":
		name := p[1]
		to = "/engines/" + url.PathEscape(name)
		if len(p) != 3 {
			http.NotFound(w, r)
			return
		}
		action := p[2]
		e := a.Engine(name)
		if e == nil {
			err = fmt.Errorf("no such engine")
			to = "/engines"
			break
		}
		switch action {
		case "enable", "disable":
			err = a.Settings.Update(func(s *Settings) error {
				for i := range s.Engines {
					if s.Engines[i].Name == name {
						s.Engines[i].Enabled = action == "enable"
						if action == "enable" {
							for j := range s.Engines {
								if j != i && engineType(s.Engines[j]) == engineType(s.Engines[i]) {
									s.Engines[j].Enabled = false
								}
							}
						}
						return nil
					}
				}
				return fmt.Errorf("no such engine")
			})
			if err == nil {
				a.SyncEngines()
			}
			to = "/engines"
			notice = "Engine " + action + "d."
		default:
			http.NotFound(w, r)
			return
		}
	case len(p) == 3 && p[0] == "requests" && p[2] == "cancel":
		to = "/requests/" + url.PathEscape(p[1])
		if j := a.Jobs.Find(p[1]); j != nil {
			j.Cancel("Calculation cancelled from the admin pages.")
		}
		notice = "Cancellation requested."
	default:
		http.NotFound(w, r)
		return
	}
	if err != nil {
		notice = err.Error()
	}
	if strings.Contains(r.Header.Get("Accept"), "application/json") {
		status := http.StatusOK
		if err != nil {
			status = http.StatusBadRequest
		}
		adminJSON(w, status, object{"notice": notice, "redirect": to})
		return
	}
	http.Redirect(w, r, to+"?notice="+url.QueryEscape(notice), http.StatusSeeOther)
}
