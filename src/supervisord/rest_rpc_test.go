package main

import (
	"net/http"
	"testing"

	"github.com/gorilla/mux"
)

func TestCreateProgramHandlerPreservesLocalRoutes(t *testing.T) {
	router, ok := NewSupervisorRestful(nil).CreateProgramHandler().(*mux.Router)
	if !ok {
		t.Fatal("CreateProgramHandler did not return a mux router")
	}

	routes := []struct {
		method string
		path   string
	}{
		{http.MethodPost, "/program/startGroup/workers"},
		{http.MethodPost, "/program/stopGroup/workers"},
		{http.MethodPost, "/program/signal/worker/TERM"},
		{http.MethodPost, "/program/signalGroup/workers/TERM"},
		{http.MethodPost, "/program/signalAll/TERM"},
		{http.MethodGet, "/program/log/worker/stdout"},
	}
	for _, route := range routes {
		req, err := http.NewRequest(route.method, route.path, nil)
		if err != nil {
			t.Fatal(err)
		}
		if !router.Match(req, &mux.RouteMatch{}) {
			t.Errorf("route %s %s is not registered", route.method, route.path)
		}
	}
}

func TestCreateSupervisorHandlerPreservesReloadRoute(t *testing.T) {
	router, ok := NewSupervisorRestful(nil).CreateSupervisorHandler().(*mux.Router)
	if !ok {
		t.Fatal("CreateSupervisorHandler did not return a mux router")
	}

	req, err := http.NewRequest(http.MethodPost, "/supervisor/reload", nil)
	if err != nil {
		t.Fatal(err)
	}
	if !router.Match(req, &mux.RouteMatch{}) {
		t.Error("route POST /supervisor/reload is not registered")
	}
}
