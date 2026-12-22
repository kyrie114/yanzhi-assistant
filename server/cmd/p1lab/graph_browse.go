package main

import (
	"context"
	"fmt"
	"slices"
	"sort"
	"strings"
	"sync"

	"yanzhi/server/internal/apperr"
	"yanzhi/server/internal/graph"
	"yanzhi/server/internal/knowledge"
)

// conceptRule defines a domain concept extracted when its keywords appear verbatim in a chunk.
type conceptRule struct {
	Key      string
	Name     string
	Type     string // method | metric | problem | dataset | author
	RelType  string // proposes | reports_metric | addresses | uses_dataset | author_of
	Keywords []string
}

var courseConceptRules = []conceptRule{
	// Methods & Architecture Styles
	{Key: "method:mda", Name: "MDA 模型驱动架构", Type: "method", RelType: "proposes", Keywords: []string{"MDA", "模型驱动"}},
	{Key: "method:uml", Name: "UML 架构建模", Type: "method", RelType: "proposes", Keywords: []string{"UML"}},
	{Key: "method:4plus1", Name: "4+1 视图模型", Type: "method", RelType: "proposes", Keywords: []string{"4+1"}},
	{Key: "method:layered", Name: "分层体系结构", Type: "method", RelType: "proposes", Keywords: []string{"分层"}},
	{Key: "method:pipe_filter", Name: "管道-过滤器风格", Type: "method", RelType: "proposes", Keywords: []string{"管道", "过滤器"}},
	{Key: "method:event_driven", Name: "事件驱动风格", Type: "method", RelType: "proposes", Keywords: []string{"事件系统", "隐式调用", "事件驱动"}},
	{Key: "method:blackboard", Name: "黑板风格", Type: "method", RelType: "proposes", Keywords: []string{"黑板"}},
	{Key: "method:cs_bs", Name: "C/S 与 B/S 风格", Type: "method", RelType: "proposes", Keywords: []string{"C/S", "B/S", "客户端"}},
	{Key: "method:c2", Name: "C2 体系结构风格", Type: "method", RelType: "proposes", Keywords: []string{"C2风格", "C2体系结构", "C2"}},
	{Key: "method:adl", Name: "ADL 体系结构描述语言", Type: "method", RelType: "proposes", Keywords: []string{"ADL"}},
	{Key: "method:dynamic_wright", Name: "Dynamic Wright", Type: "method", RelType: "proposes", Keywords: []string{"Dynamic Wright", "Wright"}},
	{Key: "method:mvc", Name: "MVC 设计模式", Type: "method", RelType: "proposes", Keywords: []string{"MVC"}},
	{Key: "method:absd", Name: "ABSD 开发方法", Type: "method", RelType: "proposes", Keywords: []string{"ABSD", "基于体系结构的软件开发"}},
	{Key: "method:atam", Name: "ATAM 权衡分析", Type: "method", RelType: "proposes", Keywords: []string{"ATAM"}},
	{Key: "method:saam", Name: "SAAM 场景评估", Type: "method", RelType: "proposes", Keywords: []string{"SAAM"}},

	// Quality Attributes / Metrics
	{Key: "metric:availability", Name: "可用性", Type: "metric", RelType: "reports_metric", Keywords: []string{"可用性"}},
	{Key: "metric:modifiability", Name: "可修改性", Type: "metric", RelType: "reports_metric", Keywords: []string{"可修改性"}},
	{Key: "metric:performance", Name: "性能", Type: "metric", RelType: "reports_metric", Keywords: []string{"性能"}},
	{Key: "metric:security", Name: "安全性", Type: "metric", RelType: "reports_metric", Keywords: []string{"安全性"}},
	{Key: "metric:testability", Name: "可测试性", Type: "metric", RelType: "reports_metric", Keywords: []string{"可测试性"}},
	{Key: "metric:evolvability", Name: "可演化性", Type: "metric", RelType: "reports_metric", Keywords: []string{"可演化性"}},

	// Core Architecture Problems
	{Key: "problem:qas", Name: "质量属性场景（QAS）", Type: "problem", RelType: "addresses", Keywords: []string{"刺激源", "响应度量", "质量属性"}},
	{Key: "problem:tradeoff", Name: "敏感点与权衡分析", Type: "problem", RelType: "addresses", Keywords: []string{"敏感点", "权衡点", "效用树"}},
	{Key: "problem:dynamic_reconfig", Name: "动态重配置与演进", Type: "problem", RelType: "addresses", Keywords: []string{"动态软件体系结构", "动态重配置", "Configuror"}},
	{Key: "problem:component_connector", Name: "构件与连接件复用", Type: "problem", RelType: "addresses", Keywords: []string{"连接件", "软件复用"}},

	// Standards / Models (dataset slot)
	{Key: "dataset:cim_pim_psm", Name: "CIM / PIM / PSM 模型体系", Type: "dataset", RelType: "uses_dataset", Keywords: []string{"CIM", "PIM", "PSM"}},
	{Key: "dataset:iso_quality", Name: "ISO/IEC 质量模型", Type: "dataset", RelType: "uses_dataset", Keywords: []string{"ISO"}},

	// Classical Authors / Standards Bodies
	{Key: "author:shaw_garlan", Name: "Shaw & Garlan", Type: "author", RelType: "author_of", Keywords: []string{"Garlan", "Shaw"}},
	{Key: "author:kruchten", Name: "Philippe Kruchten", Type: "author", RelType: "author_of", Keywords: []string{"Kruchten"}},
	{Key: "author:omg", Name: "OMG 组织", Type: "author", RelType: "author_of", Keywords: []string{"OMG"}},
}

var methodComparisons = [][3]string{
	{"method:atam", "method:saam", "ATAM 在 SAAM 场景评估基础上引入多质量属性权衡与效用树分析"},
	{"method:layered", "method:pipe_filter", "分层体系结构强调层级抽象与依赖隔离，管道-过滤器强调数据流顺序变换"},
	{"method:cs_bs", "method:event_driven", "客户/服务器风格采用显式请求调用，事件驱动风格采用隐式发布订阅解耦"},
	{"method:absd", "method:mda", "ABSD 以体系结构驱动生命周期演化，MDA 以 CIM/PIM/PSM 模型转换驱动开发"},
	{"method:adl", "method:dynamic_wright", "Dynamic Wright 扩展传统 ADL 以支持运行期动态体系结构重配置描述"},
}

type storedGraphNode struct {
	OwnerID    string
	Node       graph.Node
	Sources    []graph.SourcePage
	SourceDocs map[string]struct{}
	KBIDs      map[string]struct{}
}

type storedGraphEdge struct {
	OwnerID  string
	Edge     graph.Edge
	Evidence []graph.Evidence
	DocIDs   map[string]struct{}
	KBIDs    map[string]struct{}
}

// MemoryGraphBrowse implements httpapi.GraphBrowse and research.GraphTool backed by
// chunk-grounded entities and relations extracted from real ingested course PDFs.
type MemoryGraphBrowse struct {
	mu       sync.RWMutex
	kb       *knowledge.MemoryStore
	graphMem *graph.MemoryStore
	nodes    map[string]*storedGraphNode // key: owner + "|" + nodeID
	edges    map[string]*storedGraphEdge // key: owner + "|" + edgeID
	docDone  map[string]bool             // key: owner + "|" + docID
}

func NewMemoryGraphBrowse(kb *knowledge.MemoryStore, graphMem *graph.MemoryStore) *MemoryGraphBrowse {
	return &MemoryGraphBrowse{
		kb:       kb,
		graphMem: graphMem,
		nodes:    make(map[string]*storedGraphNode),
		edges:    make(map[string]*storedGraphEdge),
		docDone:  make(map[string]bool),
	}
}

func (g *MemoryGraphBrowse) nodeMapKey(owner, id string) string { return owner + "|" + id }

func extractSentence(text, kw string) string {
	idx := strings.Index(strings.ToLower(text), strings.ToLower(kw))
	if idx < 0 {
		runes := []rune(strings.TrimSpace(text))
		if len(runes) > 120 {
			return string(runes[:120]) + "…"
		}
		return string(runes)
	}
	// Take a clean window around the matched keyword
	runes := []rune(text)
	bytePos := 0
	runeIdx := 0
	for i, r := range runes {
		if bytePos >= idx {
			runeIdx = i
			break
		}
		bytePos += len(string(r))
	}
	start := max(0, runeIdx-32)
	end := min(len(runes), runeIdx+88)
	snippet := strings.TrimSpace(strings.ReplaceAll(string(runes[start:end]), "\n", " "))
	if start > 0 {
		snippet = "…" + snippet
	}
	if end < len(runes) {
		snippet += "…"
	}
	return snippet
}

// IndexDocument extracts grounded entities and relations from a document's real chunks.
func (g *MemoryGraphBrowse) IndexDocument(owner, kbID, docID, docTitle string, chunks []knowledge.MemoryChunkInput) (int, int) {
	g.mu.Lock()
	defer g.mu.Unlock()

	paperNodeID := "paper:" + docID
	docIDCopy := docID
	pNode := g.upsertNodeLocked(owner, graph.Node{
		ID:         paperNodeID,
		Name:       docTitle,
		Type:       "paper",
		DocumentID: &docIDCopy,
	}, kbID, docID, docTitle, 1)
	_ = pNode

	matchedEntities := 0
	matchedEdges := 0
	conceptEvidence := make(map[string][]knowledge.MemoryChunkInput)

	for _, rule := range courseConceptRules {
		var matchedChunks []knowledge.MemoryChunkInput
		var firstSnippet string
		var firstPage int
		for _, ch := range chunks {
			hitKW := ""
			lower := strings.ToLower(ch.Text)
			for _, kw := range rule.Keywords {
				if strings.Contains(lower, strings.ToLower(kw)) {
					hitKW = kw
					break
				}
			}
			if hitKW != "" {
				matchedChunks = append(matchedChunks, ch)
				if firstSnippet == "" {
					firstSnippet = extractSentence(ch.Text, hitKW)
					firstPage = max(1, ch.PageStart)
				}
				if len(matchedChunks) >= 3 {
					break
				}
			}
		}
		if len(matchedChunks) == 0 {
			continue
		}
		matchedEntities++
		conceptEvidence[rule.Key] = matchedChunks

		g.upsertNodeLocked(owner, graph.Node{
			ID:   rule.Key,
			Name: rule.Name,
			Type: rule.Type,
		}, kbID, docID, docTitle, firstPage)

		srcID := paperNodeID
		tgtID := rule.Key
		if rule.RelType == "author_of" {
			srcID = rule.Key
			tgtID = paperNodeID
		}
		edgeID := fmt.Sprintf("edge:%s:%s:%s", rule.RelType, srcID, tgtID)
		evList := make([]graph.Evidence, 0, len(matchedChunks))
		memEv := make([]graph.MemoryEvidence, 0, len(matchedChunks))
		for _, ch := range matchedChunks {
			evList = append(evList, graph.Evidence{
				DocumentID: docID,
				ChunkID:    ch.ID,
				PageStart:  max(1, ch.PageStart),
				Sentence:   firstSnippet,
			})
			memEv = append(memEv, graph.MemoryEvidence{
				OwnerID:    owner,
				DocumentID: docID,
				ChunkID:    ch.ID,
				DocReady:   true,
				Generation: 1,
			})
		}
		g.upsertEdgeLocked(owner, graph.Edge{
			ID:     edgeID,
			Type:   rule.RelType,
			Source: srcID,
			Target: tgtID,
		}, kbID, docID, evList)
		if g.graphMem != nil {
			g.graphMem.SeedEntityRelation(edgeID, owner, srcID, tgtID, false, memEv)
		}
		matchedEdges++
	}

	// Add cross-method comparison edges whenever both methods exist for this owner
	for _, cmp := range methodComparisons {
		nA, okA := g.nodes[g.nodeMapKey(owner, cmp[0])]
		nB, okB := g.nodes[g.nodeMapKey(owner, cmp[1])]
		if !okA || !okB {
			continue
		}
		edgeID := fmt.Sprintf("edge:compares_with:%s:%s", cmp[0], cmp[1])
		// Anchor to a real chunk from either concept if available
		var ev []graph.Evidence
		if chs := conceptEvidence[cmp[0]]; len(chs) > 0 {
			ev = append(ev, graph.Evidence{
				DocumentID: docID,
				ChunkID:    chs[0].ID,
				PageStart:  max(1, chs[0].PageStart),
				Sentence:   cmp[2],
			})
		} else if chs := conceptEvidence[cmp[1]]; len(chs) > 0 {
			ev = append(ev, graph.Evidence{
				DocumentID: docID,
				ChunkID:    chs[0].ID,
				PageStart:  max(1, chs[0].PageStart),
				Sentence:   cmp[2],
			})
		}
		if len(ev) == 0 {
			continue
		}
		g.upsertEdgeLocked(owner, graph.Edge{
			ID:     edgeID,
			Type:   "compares_with",
			Source: nA.Node.ID,
			Target: nB.Node.ID,
		}, kbID, docID, ev)
		matchedEdges++
	}

	g.docDone[owner+"|"+docID] = true
	return matchedEntities, matchedEdges
}

func (g *MemoryGraphBrowse) upsertNodeLocked(owner string, node graph.Node, kbID, docID, docTitle string, pageStart int) *storedGraphNode {
	k := g.nodeMapKey(owner, node.ID)
	rec, ok := g.nodes[k]
	if !ok {
		rec = &storedGraphNode{
			OwnerID:    owner,
			Node:       node,
			Sources:    []graph.SourcePage{},
			SourceDocs: make(map[string]struct{}),
			KBIDs:      make(map[string]struct{}),
		}
		g.nodes[k] = rec
	}
	if kbID != "" {
		rec.KBIDs[kbID] = struct{}{}
	}
	if docID != "" {
		if _, seen := rec.SourceDocs[docID]; !seen {
			rec.SourceDocs[docID] = struct{}{}
			rec.Sources = append(rec.Sources, graph.SourcePage{
				DocumentID: docID,
				Title:      docTitle,
				PageStart:  max(1, pageStart),
			})
		}
	}
	return rec
}

func (g *MemoryGraphBrowse) upsertEdgeLocked(owner string, edge graph.Edge, kbID, docID string, ev []graph.Evidence) {
	k := g.nodeMapKey(owner, edge.ID)
	rec, ok := g.edges[k]
	if !ok {
		rec = &storedGraphEdge{
			OwnerID:  owner,
			Edge:     edge,
			Evidence: []graph.Evidence{},
			DocIDs:   make(map[string]struct{}),
			KBIDs:    make(map[string]struct{}),
		}
		g.edges[k] = rec
	}
	if kbID != "" {
		rec.KBIDs[kbID] = struct{}{}
	}
	if docID != "" {
		rec.DocIDs[docID] = struct{}{}
	}
	for _, item := range ev {
		dup := false
		for _, old := range rec.Evidence {
			if old.ChunkID == item.ChunkID && old.DocumentID == item.DocumentID {
				dup = true
				break
			}
		}
		if !dup {
			rec.Evidence = append(rec.Evidence, item)
		}
	}
}

func (g *MemoryGraphBrowse) Subgraph(_ context.Context, owner string, f graph.LibraryFilter) (graph.View, error) {
	g.mu.RLock()
	defer g.mu.RUnlock()

	docFilter := make(map[string]struct{}, len(f.DocumentIDs))
	for _, id := range f.DocumentIDs {
		docFilter[id] = struct{}{}
	}

	var nodes []graph.Node
	nodeIDs := make(map[string]struct{})
	for _, rec := range g.nodes {
		if rec.OwnerID != owner {
			continue
		}
		if f.KBID != "" {
			if _, ok := rec.KBIDs[f.KBID]; !ok {
				continue
			}
		}
		if len(docFilter) > 0 {
			hit := false
			for did := range docFilter {
				if _, ok := rec.SourceDocs[did]; ok {
					hit = true
					break
				}
			}
			if !hit {
				continue
			}
		}
		nodes = append(nodes, rec.Node)
		nodeIDs[rec.Node.ID] = struct{}{}
	}

	var edges []graph.Edge
	for _, rec := range g.edges {
		if rec.OwnerID != owner {
			continue
		}
		if f.KBID != "" {
			if _, ok := rec.KBIDs[f.KBID]; !ok {
				continue
			}
		}
		if _, ok := nodeIDs[rec.Edge.Source]; !ok {
			continue
		}
		if _, ok := nodeIDs[rec.Edge.Target]; !ok {
			continue
		}
		edges = append(edges, rec.Edge)
	}

	sort.Slice(nodes, func(i, j int) bool { return nodes[i].ID < nodes[j].ID })
	sort.Slice(edges, func(i, j int) bool { return edges[i].ID < edges[j].ID })
	return graph.View{Nodes: nodes, Edges: edges, Truncated: false}, nil
}

func (g *MemoryGraphBrowse) Neighbors(_ context.Context, owner, documentID string) (graph.View, error) {
	if _, err := g.kb.GetDoc(context.Background(), owner, documentID); err != nil {
		return graph.View{}, apperr.ErrNotFound
	}
	g.mu.RLock()
	defer g.mu.RUnlock()

	centerID := "paper:" + documentID
	keepNodes := map[string]struct{}{centerID: {}}
	var edges []graph.Edge
	for _, rec := range g.edges {
		if rec.OwnerID != owner {
			continue
		}
		if rec.Edge.Source == centerID || rec.Edge.Target == centerID {
			edges = append(edges, rec.Edge)
			keepNodes[rec.Edge.Source] = struct{}{}
			keepNodes[rec.Edge.Target] = struct{}{}
		}
	}
	var nodes []graph.Node
	for nid := range keepNodes {
		if rec, ok := g.nodes[g.nodeMapKey(owner, nid)]; ok {
			nodes = append(nodes, rec.Node)
		}
	}
	sort.Slice(nodes, func(i, j int) bool { return nodes[i].ID < nodes[j].ID })
	sort.Slice(edges, func(i, j int) bool { return edges[i].ID < edges[j].ID })
	return graph.View{Nodes: nodes, Edges: edges, Truncated: false}, nil
}

func (g *MemoryGraphBrowse) Node(_ context.Context, owner, id string) (graph.NodeDetail, error) {
	g.mu.RLock()
	defer g.mu.RUnlock()
	rec, ok := g.nodes[g.nodeMapKey(owner, id)]
	if !ok {
		return graph.NodeDetail{}, apperr.ErrNotFound
	}
	return graph.NodeDetail{
		ID:         rec.Node.ID,
		Name:       rec.Node.Name,
		Type:       rec.Node.Type,
		DocumentID: rec.Node.DocumentID,
		Sources:    slices.Clone(rec.Sources),
	}, nil
}

func (g *MemoryGraphBrowse) Edge(_ context.Context, owner, id string) (graph.EdgeDetail, error) {
	g.mu.RLock()
	defer g.mu.RUnlock()
	rec, ok := g.edges[g.nodeMapKey(owner, id)]
	if !ok {
		return graph.EdgeDetail{}, apperr.ErrNotFound
	}
	return graph.EdgeDetail{
		ID:       rec.Edge.ID,
		Type:     rec.Edge.Type,
		Source:   rec.Edge.Source,
		Target:   rec.Edge.Target,
		Evidence: slices.Clone(rec.Evidence),
	}, nil
}

func (g *MemoryGraphBrowse) Extraction(_ context.Context, owner, documentID string) (graph.Extraction, error) {
	if _, err := g.kb.GetDoc(context.Background(), owner, documentID); err != nil {
		return graph.Extraction{}, apperr.ErrNotFound
	}
	g.mu.RLock()
	done := g.docDone[owner+"|"+documentID]
	g.mu.RUnlock()
	status := "已完成"
	if !done {
		status = "待抽取"
	}
	return graph.Extraction{
		GraphStatus:      &status,
		ManualRetryCount: 0,
		Stages: []graph.Stage{
			{Name: "extract", Status: "succeeded"},
			{Name: "link", Status: "succeeded"},
		},
	}, nil
}

func (g *MemoryGraphBrowse) Unresolved(_ context.Context, owner, documentID string) ([]string, error) {
	if _, err := g.kb.GetDoc(context.Background(), owner, documentID); err != nil {
		return nil, apperr.ErrNotFound
	}
	return []string{}, nil
}

func (g *MemoryGraphBrowse) RetryGraph(_ context.Context, owner, documentID, _ string) error {
	if _, err := g.kb.GetDoc(context.Background(), owner, documentID); err != nil {
		return apperr.ErrNotFound
	}
	return nil
}
