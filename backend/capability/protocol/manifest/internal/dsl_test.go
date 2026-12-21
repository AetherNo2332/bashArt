package internal

import (
	"errors"
	"testing"

	"bashart/backend/capability/protocol/api"
)

func dslTestRequest(duration int) api.GenerationRequest {
	return api.GenerationRequest{
		Model: "video-1", Prompt: "a cat", Instructions: "be brief",
		Duration: duration, AspectRatio: "9:16", Resolution: "720p",
		ProviderOptions: map[string]map[string]any{
			"newapi-channel-1": {"prompt_extend": true},
		},
		Images: []api.MediaReference{
			{Kind: "image", Role: "second", URL: "https://cdn.example/second.png", Order: 2},
			{Kind: "image", Role: "first", URL: "https://cdn.example/first.png", Order: 1},
		},
		Videos: []api.MediaReference{{Kind: "video", URL: "https://cdn.example/motion.mp4"}},
	}
}

func TestDSLCoalescePicksFirstNonEmpty(t *testing.T) {
	ctx := dslContext(dslTestRequest(8))
	node := map[string]any{"$coalesce": []any{
		map[string]any{"$ref": "request.quality"},
		map[string]any{"$ref": "request.resolution"},
		"fallback",
	}}
	got, err := evalExpr(node, ctx)
	if err != nil {
		t.Fatal(err)
	}
	if got != "720p" {
		t.Fatalf("coalesce = %v, want 720p", got)
	}
}

func TestDSLOmitEmptyDropsKey(t *testing.T) {
	ctx := dslContext(dslTestRequest(8))
	node := map[string]any{
		"model":      map[string]any{"$ref": "request.model"},
		"resolution": map[string]any{"$omitEmpty": map[string]any{"$ref": "request.quality"}},
	}
	got, err := evalExpr(node, ctx)
	if err != nil {
		t.Fatal(err)
	}
	object := got.(map[string]any)
	if _, exists := object["resolution"]; exists {
		t.Fatalf("empty key was not omitted: %#v", object)
	}
	if object["model"] != "video-1" {
		t.Fatalf("model = %v", object["model"])
	}
}

func TestDSLToStringConvertsNumber(t *testing.T) {
	ctx := dslContext(dslTestRequest(8))
	got, err := evalExpr(map[string]any{"$toString": map[string]any{"$ref": "request.duration"}}, ctx)
	if err != nil {
		t.Fatal(err)
	}
	if got != "8" {
		t.Fatalf("toString = %v, want 8", got)
	}
}

func TestDSLConcatArraysFlattens(t *testing.T) {
	ctx := dslContext(dslTestRequest(8))
	node := map[string]any{"$concatArrays": []any{
		map[string]any{"$ref": "request.images"},
		map[string]any{"$ref": "request.videos"},
	}}
	got, err := evalExpr(node, ctx)
	if err != nil {
		t.Fatal(err)
	}
	array := got.([]any)
	if len(array) != 3 {
		t.Fatalf("concat length = %d, want 3", len(array))
	}
}

func TestDSLIfAndGtSelectBranch(t *testing.T) {
	node := map[string]any{"$if": map[string]any{
		"condition": map[string]any{"$gt": []any{map[string]any{"$ref": "request.duration"}, 0}},
		"then":      map[string]any{"$ref": "request.duration"},
		"else":      5,
	}}
	positive, err := evalExpr(node, dslContext(dslTestRequest(8)))
	if err != nil {
		t.Fatal(err)
	}
	if positive != float64(8) {
		t.Fatalf("positive branch = %v", positive)
	}
	zero, err := evalExpr(node, dslContext(dslTestRequest(0)))
	if err != nil {
		t.Fatal(err)
	}
	if zero != 5 {
		t.Fatalf("zero branch = %v", zero)
	}
}

func TestDSLMapSortsByOrderAndBindsRole(t *testing.T) {
	ctx := dslContext(dslTestRequest(8))
	node := map[string]any{"$map": map[string]any{
		"from": map[string]any{"$sortByOrder": map[string]any{"$ref": "request.images"}},
		"as":   "media",
		"in": map[string]any{
			"role": map[string]any{"$ref": "media.role"},
			"url":  map[string]any{"$ref": "media.value"},
		},
	}}
	got, err := evalExpr(node, ctx)
	if err != nil {
		t.Fatal(err)
	}
	items := got.([]any)
	if len(items) != 2 {
		t.Fatalf("map length = %d, want 2", len(items))
	}
	first := items[0].(map[string]any)
	if first["role"] != "first" || first["url"] != "https://cdn.example/first.png" {
		t.Fatalf("first item = %#v", first)
	}
}

func TestDSLFailsClosedOnUnsupportedOrMalformedExpressions(t *testing.T) {
	ctx := dslContext(dslTestRequest(8))
	cases := []any{
		map[string]any{"$bogus": 1},
		map[string]any{"$map": map[string]any{"from": []any{}, "in": 1}},
		map[string]any{"$coalesce": "not-an-array"},
		map[string]any{"$if": map[string]any{"then": 1}},
		map[string]any{"$gt": []any{"a", "b"}},
	}
	for _, node := range cases {
		if _, err := evalExpr(node, ctx); !errors.Is(err, api.ErrInvalidManifest) {
			t.Fatalf("node %#v: err = %v, want ErrInvalidManifest", node, err)
		}
	}
}
