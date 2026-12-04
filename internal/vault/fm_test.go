package vault

import (
	"bytes"
	"reflect"
	"testing"
)

const conceptNote = `---
title: Emergent Agent Behavior
date: 2026-03-18
type: concept
status: seedling
tags: [concept, ai, onboarding]
related: ["[[Concepts/Widget]]", "[[Ideas/Active Idea One]]"]
aliases:
  - eab
  - emergent-behavior
source: "https://example.com"
---

# Emergent Agent Behavior

Body text with a [[wiki-link]].
`

func TestParseFrontMatterScalars(t *testing.T) {
	fm, body, ok := ParseNote([]byte(conceptNote))
	if !ok {
		t.Fatal("note with front matter must parse as having front matter")
	}
	for key, want := range map[string]string{
		"title":  "Emergent Agent Behavior",
		"date":   "2026-03-18",
		"type":   "concept",
		"status": "seedling",
		"source": "https://example.com",
	} {
		if got := fm.Get(key); got != want {
			t.Errorf("Get(%q) = %q, want %q", key, got, want)
		}
	}
	if string(body) != "\n# Emergent Agent Behavior\n\nBody text with a [[wiki-link]].\n" {
		t.Errorf("body wrong: %q", body)
	}
}

func TestParseFrontMatterLists(t *testing.T) {
	fm, _, _ := ParseNote([]byte(conceptNote))
	if got := fm.List("tags"); !reflect.DeepEqual(got, []string{"concept", "ai", "onboarding"}) {
		t.Errorf("List(tags) = %v", got)
	}
	if got := fm.List("related"); !reflect.DeepEqual(got, []string{"[[Concepts/Widget]]", "[[Ideas/Active Idea One]]"}) {
		t.Errorf("List(related) = %v (quoted wiki-links with commas must survive)", got)
	}
	if got := fm.List("aliases"); !reflect.DeepEqual(got, []string{"eab", "emergent-behavior"}) {
		t.Errorf("List(aliases) = %v (block list under a bare key)", got)
	}
}

func TestParseNoteWithoutFrontMatter(t *testing.T) {
	raw := "# Just a heading\n\ntext\n"
	fm, body, ok := ParseNote([]byte(raw))
	if ok {
		t.Fatal("note without front matter must not report front matter")
	}
	if fm != nil {
		t.Fatal("fm must be nil without front matter")
	}
	if string(body) != raw {
		t.Errorf("body must be the whole file, got %q", body)
	}
}

func TestFrontMatterRoundTripIsByteIdentical(t *testing.T) {
	fm, body, _ := ParseNote([]byte(conceptNote))
	out := RenderNote(fm, body)
	if !bytes.Equal(out, []byte(conceptNote)) {
		t.Errorf("round trip must be byte-identical.\n got: %q\nwant: %q", out, conceptNote)
	}
}

func TestSetScalarReplacesOnlyThatLine(t *testing.T) {
	fm, body, _ := ParseNote([]byte(conceptNote))
	fm.SetScalar("status", "active")
	if fm.Get("status") != "active" {
		t.Error("SetScalar must change the value")
	}
	if fm.Get("title") != "Emergent Agent Behavior" || fm.Get("source") != "https://example.com" {
		t.Error("SetScalar must not disturb other fields")
	}
	if got := fm.List("tags"); !reflect.DeepEqual(got, []string{"concept", "ai", "onboarding"}) {
		t.Errorf("SetScalar must not disturb lists: %v", got)
	}
	want := "---\ntitle: Emergent Agent Behavior\ndate: 2026-03-18\ntype: concept\nstatus: active\n" +
		"tags: [concept, ai, onboarding]\nrelated: [\"[[Concepts/Widget]]\", \"[[Ideas/Active Idea One]]\"]\n" +
		"aliases:\n  - eab\n  - emergent-behavior\nsource: \"https://example.com\"\n---\n"
	if string(RenderNote(fm, body)) != want+string(body) {
		t.Errorf("SetScalar output wrong:\n got: %q\nwant: %q", RenderNote(fm, body), want+string(body))
	}
}

func TestSetScalarOnMissingKeyAppends(t *testing.T) {
	fm, _, _ := ParseNote([]byte(conceptNote))
	fm.SetScalar("reviewed", "2026-04-01")
	if fm.Get("reviewed") != "2026-04-01" {
		t.Error("SetScalar must append missing keys")
	}
}

func TestSetListWritesCanonicalFlowList(t *testing.T) {
	fm, _, _ := ParseNote([]byte(conceptNote))
	fm.SetList("tags", []string{"concept", "security"})
	if got := fm.List("tags"); !reflect.DeepEqual(got, []string{"concept", "security"}) {
		t.Errorf("SetList then List = %v", got)
	}
	// replacing a key that had block children must drop the children
	fm.SetList("aliases", []string{"eab"})
	if got := fm.List("aliases"); !reflect.DeepEqual(got, []string{"eab"}) {
		t.Errorf("SetList over block list = %v", got)
	}
}

func TestCanonicalFrontMatterForNewNote(t *testing.T) {
	fm := CanonicalFrontMatter(
		Scalar("title", "Fresh Note"),
		Scalar("date", "2026-12-04"),
		Scalar("type", "idea"),
		Scalar("status", "seedling"),
		List("tags", []string{"idea", "fresh"}),
		List("related", []string{"[[Concepts/Widget]]"}),
	)
	want := "---\ntitle: Fresh Note\ndate: 2026-12-04\ntype: idea\nstatus: seedling\ntags: [idea, fresh]\nrelated: [\"[[Concepts/Widget]]\"]\n---\n"
	if got := string(RenderNote(fm, []byte(""))); got != want {
		t.Errorf("canonical front matter:\n got: %q\nwant: %q", got, want)
	}
}
