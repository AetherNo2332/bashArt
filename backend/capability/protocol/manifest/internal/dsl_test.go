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
		map[string]any{"$filter": map[string]any{"from": []any{}, "where": 1}},
		map[string]any{"$eq": []any{1}},
		map[string]any{"$in": []any{"a", "b"}},
		map[string]any{"$and": "not-an-array"},
	}
	for _, node := range cases {
		if _, err := evalExpr(node, ctx); !errors.Is(err, api.ErrInvalidManifest) {
			t.Fatalf("node %#v: err = %v, want ErrInvalidManifest", node, err)
		}
	}
}

func TestDSLFilterKeepsMatchingItems(t *testing.T) {
	ctx := dslContext(dslTestRequest(8))
	node := map[string]any{"$filter": map[string]any{
		"from": map[string]any{"$sortByOrder": map[string]any{"$ref": "request.images"}},
		"as":   "media",
		"where": map[string]any{"$in": []any{
			map[string]any{"$ref": "media.role"}, []any{"first_frame", "first"},
		}},
	}}
	got, err := evalExpr(node, ctx)
	if err != nil {
		t.Fatal(err)
	}
	items := got.([]any)
	if len(items) != 1 {
		t.Fatalf("filtered length = %d, want 1: %#v", len(items), items)
	}
	first := items[0].(map[string]any)
	if first["role"] != "first" || first["url"] != "https://cdn.example/first.png" {
		t.Fatalf("filtered item = %#v", first)
	}
}

func TestDSLLenReportsArrayAndStringSizes(t *testing.T) {
	ctx := dslContext(dslTestRequest(8))
	arrayLen, err := evalExpr(map[string]any{"$len": map[string]any{"$ref": "request.images"}}, ctx)
	if err != nil {
		t.Fatal(err)
	}
	if arrayLen != float64(2) {
		t.Fatalf("array len = %v, want 2", arrayLen)
	}
	textLen, err := evalExpr(map[string]any{"$len": map[string]any{"$ref": "request.prompt"}}, ctx)
	if err != nil {
		t.Fatal(err)
	}
	if textLen != float64(len("a cat")) {
		t.Fatalf("string len = %v, want %d", textLen, len("a cat"))
	}
}

func TestDSLEqAndIn(t *testing.T) {
	ctx := dslContext(dslTestRequest(8))
	eq, err := evalExpr(map[string]any{"$eq": []any{
		map[string]any{"$ref": "request.resolution"}, "720p",
	}}, ctx)
	if err != nil {
		t.Fatal(err)
	}
	if eq != true {
		t.Fatalf("eq = %v, want true", eq)
	}
	in, err := evalExpr(map[string]any{"$in": []any{
		map[string]any{"$ref": "request.aspectRatio"}, []any{"1:1", "9:16"},
	}}, ctx)
	if err != nil {
		t.Fatal(err)
	}
	if in != true {
		t.Fatalf("in = %v, want true", in)
	}
	and, err := evalExpr(map[string]any{"$and": []any{
		map[string]any{"$gt": []any{map[string]any{"$len": map[string]any{"$ref": "request.images"}}, 0}},
		map[string]any{"$eq": []any{map[string]any{"$len": map[string]any{"$ref": "request.images"}}, 2}},
	}}, ctx)
	if err != nil {
		t.Fatal(err)
	}
	if and != true {
		t.Fatalf("and = %v, want true", and)
	}
	andFalse, err := evalExpr(map[string]any{"$and": []any{
		map[string]any{"$gt": []any{map[string]any{"$len": map[string]any{"$ref": "request.videos"}}, 1}},
		map[string]any{"$eq": []any{map[string]any{"$len": map[string]any{"$ref": "request.images"}}, 2}},
	}}, ctx)
	if err != nil {
		t.Fatal(err)
	}
	if andFalse != false {
		t.Fatalf("and false = %v, want false", andFalse)
	}
}

func TestDSLDataMimeAndPayloadSplitDataURL(t *testing.T) {
	request := dslTestRequest(8)
	request.Images = []api.MediaReference{
		{Kind: "image", Role: "first", DataURL: "data:image/png;base64,AAAA"},
		{Kind: "image", Role: "reference", URL: "https://cdn.example/ref.png"},
	}
	ctx := dslContext(request)
	mime, err := evalExpr(map[string]any{"$dataMime": map[string]any{
		"$ref": "request.images.0.dataUrl",
	}}, ctx)
	if err != nil {
		t.Fatal(err)
	}
	if mime != "image/png" {
		t.Fatalf("mime = %v, want image/png", mime)
	}
	payload, err := evalExpr(map[string]any{"$dataPayload": map[string]any{
		"$ref": "request.images.0.dataUrl",
	}}, ctx)
	if err != nil {
		t.Fatal(err)
	}
	if payload != "AAAA" {
		t.Fatalf("payload = %v, want AAAA", payload)
	}
	// A plain URL is not a data URL: mime falls back, payload passes through.
	plain, err := evalExpr(map[string]any{"$dataPayload": map[string]any{"$ref": "request.images.1.url"}}, ctx)
	if err != nil {
		t.Fatal(err)
	}
	if plain != "https://cdn.example/ref.png" {
		t.Fatalf("plain payload = %v", plain)
	}
}
