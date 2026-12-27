package api_test

import (
	"testing"

	"github.com/Teslyar75/Go_Web_Star_Typing/internal/api"
)

func TestStage6Terraformer(t *testing.T) {
	t.Setenv("TRANSLATE_OFFLINE", "1")
	h := setup(t)
	a, b := pilot(t, h, "TfA"), pilot(t, h, "TfB")
	g := anon(t, h)

	guest := g.obj("GET", "/api/terraformer", nil)
	if guest["pilot"] != nil || guest["blueprint"] != nil {
		t.Fatal(guest)
	}
	if _, ok := guest["cefr"].(map[string]any); !ok {
		t.Fatal(guest)
	}

	bp := J{"kind": "terraformer_trainer", "version": 7, "cells": []any{}}
	saved := a.obj("PUT", "/api/terraformer/blueprint", J{"blueprint": bp, "rev": 0})
	if int(s2N(saved["rev"])) != 1 {
		t.Fatal(saved)
	}
	a.do(409, "PUT", "/api/terraformer/blueprint", J{"blueprint": bp, "rev": 0})
	st := a.obj("GET", "/api/terraformer", nil)
	if int(s2N(st["rev"])) != 1 || st["pilot"] == nil {
		t.Fatal(st)
	}
	choice := a.obj("PUT", "/api/terraformer/choice", J{"robot": "a1"})
	if choice["cefr"] != "a1" {
		t.Fatal(choice)
	}
	a.obj("PUT", "/api/terraformer/choice", J{"robot": "s1000"})
	a.do(404, "PUT", "/api/terraformer/choice", J{"robot": "nope"})

	bst := b.obj("GET", "/api/terraformer", nil)
	if bst["blueprint"] != nil {
		t.Fatal("isolation", bst)
	}

	a.obj("PUT", "/api/terraformer/blueprint", J{"blueprint": bp, "rev": 1, "archive": true})
	if !api.Handles("GET", "/api/terraformer") || !api.Handles("PUT", "/api/terraformer/blueprint") {
		t.Fatal("handles")
	}
}
