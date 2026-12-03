package qa

import "testing"

func TestDecoderDropsUnknownAndSplitsMarker(t *testing.T) {
	d := NewDecoder([]Alias{{Name: "c1", Title: "论文", Page: 4, ChunkID: "chunk"}})
	a := d.Push("数据集 [[c")
	b := d.Push("1]] 和 [[c9]]")
	c := d.Flush()
	visible := a + b + c
	if stringsContains(visible, "[[") {
		t.Fatalf("marker leaked: %q", visible)
	}
	used := d.Used()
	if len(used) != 1 || used[0].Name != "c1" {
		t.Fatalf("%+v", used)
	}
	answer, cites, kind := Finalize(visible, used, false)
	if kind != "kb" || len(cites) != 1 || Label(cites[0].Title, cites[0].Page) != "论文, 第 4 页" {
		t.Fatalf("%s %s %+v", answer, kind, cites)
	}
}

func TestRefuseWithoutAlias(t *testing.T) {
	answer, cites, kind := Finalize("随便写", nil, false)
	if answer != Refusal || cites != nil || kind != "refused" {
		t.Fatalf("%s %s", answer, kind)
	}
}

func TestSmalltalk(t *testing.T) {
	if !IsSmalltalk("你好") || IsSmalltalk("这篇论文用了什么数据集") {
		t.Fatal("smalltalk rule")
	}
}

func TestDecoderWebAliasesAndFinalize(t *testing.T) {
	aliases := []Alias{
		{Name: "c1", Origin: "kb", Title: "本地论文", Page: 2, ChunkID: "chk-1", DocID: "doc-1"},
		{Name: "w1", Origin: "web", Title: "公开文档", URL: "https://example.org/spec"},
	}
	d := NewDecoder(aliases)
	vis := d.Push("外部说明 [[w1]] 与不存在 [[w9]]") + d.Flush()
	if stringsContains(vis, "[[") {
		t.Fatalf("marker leaked: %q", vis)
	}
	if len(d.Used()) != 1 || d.Used()[0].Origin != "web" {
		t.Fatalf("expected only w1 used, got %+v", d.Used())
	}
	ans, cites, kind := Finalize(vis, d.Used(), false)
	if kind != "web" || len(cites) != 1 || !stringsContains(ans, "知识库中未找到相关依据") {
		t.Fatalf("unexpected web-only Finalize: kind=%s cites=%+v ans=%q", kind, cites, ans)
	}

	// Mixed KB + Web resolves to answer_kind "kb" and keeps both aliases.
	d2 := NewDecoder(aliases)
	vis2 := d2.Push("本地 [[c1]] 结合网页 [[w1]]") + d2.Flush()
	ans2, cites2, kind2 := Finalize(vis2, d2.Used(), false)
	if kind2 != "kb" || len(cites2) != 2 || ans2 != "本地  结合网页" {
		t.Fatalf("unexpected mixed Finalize: kind=%s cites=%+v ans=%q", kind2, cites2, ans2)
	}
}

func stringsContains(s, sub string) bool {
	return len(s) >= len(sub) && (s == sub || len(sub) == 0 || indexOf(s, sub) >= 0)
}

func indexOf(s, sub string) int {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return i
		}
	}
	return -1
}
