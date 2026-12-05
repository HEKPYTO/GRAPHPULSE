package estimator

import (
	"errors"
	"math"
	"math/bits"
	"math/rand/v2"
	"slices"
	"sort"
)

const (
	headMainIndex = 0
	headAuxIndex  = 1
	tailMainIndex = 2
	tailAuxIndex  = 3
	bootstraps    = 200

	DefaultMaxTrackedNodes = 2_000_000
	DefaultMaxBudgetEdges  = 2_000_000
	DefaultMaxDegree       = 1_000_000
	maxReservoirPrealloc   = 4096
)

var (
	ErrTrackedNodes  = errors.New("estimator: tracked node limit exceeded")
	ErrBudget        = errors.New("estimator: budget edge limit exceeded")
	ErrDegree        = errors.New("estimator: node degree limit exceeded")
	ErrEdgesOverflow = errors.New("estimator: edge counter overflow")
)

type Config struct {
	PHead           float64 `json:"p_head"`
	PTail           float64 `json:"p_tail"`
	HeadMain        float64 `json:"head_main"`
	HeadAux         float64 `json:"head_aux"`
	TailMain        float64 `json:"tail_main"`
	TailAux         float64 `json:"tail_aux"`
	Seed            uint64  `json:"seed"`
	TauMinNodes     int     `json:"-"`
	MaxTrackedNodes int     `json:"-"`
	MaxBudgetEdges  int     `json:"-"`
	MaxDegree       uint64  `json:"-"`
}

type Bin struct {
	Lower     uint64     `json:"lower"`
	Upper     uint64     `json:"upper"`
	NDCC      float64    `json:"ndcc"`
	WDCC      float64    `json:"wdcc"`
	NDCCTri   [2]float64 `json:"ndcc_interval"`
	WDCCTri   [2]float64 `json:"wdcc_interval"`
	Valid     bool       `json:"valid"`
	HeadNodes int        `json:"head_nodes"`
	TailNodes int        `json:"tail_nodes"`
}

type Result struct {
	Edges       uint64 `json:"edges"`
	Nodes       uint64 `json:"nodes"`
	Bins        []Bin  `json:"bins"`
	Tau         uint64 `json:"tau"`
	BudgetEdges uint64 `json:"budget_edges"`
	HeadNodes   int    `json:"head_nodes"`
	TailNodes   int    `json:"tail_nodes"`
}

type Stats struct {
	HeadNodes     int
	TailNodes     int
	HeadTriangles int
	TailTriangles int
	BudgetEdges   uint64
	Edges         uint64
}

type edgePair struct {
	src uint64
	dst uint64
}

type reservoir struct {
	budget    int
	counter   uint64
	edges     []edgePair
	neighbors map[uint64]map[uint64]int
}

type Estimator struct {
	cfg           Config
	rng           *rand.Rand
	headDegrees   map[uint64]uint64
	tailCounts    map[uint64]uint64
	headTriangles map[uint64]float64
	tailTriangles map[uint64]float64
	samples       [4]reservoir
	scratch       []uint64
	edges         uint64
	err           error
}

type binEntry struct {
	id        uint64
	triangles float64
	wedges    float64
	lcc       float64
}

func New(cfg Config, mHint uint64) *Estimator {
	cfg = applyDefaults(cfg)
	e := &Estimator{
		cfg:           cfg,
		rng:           rand.New(rand.NewPCG(cfg.Seed, cfg.Seed^0x9e3779b97f4a7c15)),
		headDegrees:   make(map[uint64]uint64),
		tailCounts:    make(map[uint64]uint64),
		headTriangles: make(map[uint64]float64),
		tailTriangles: make(map[uint64]float64),
	}
	budgets := reservoirBudgets(cfg, mHint)
	indices := [4]int{headMainIndex, headAuxIndex, tailMainIndex, tailAuxIndex}
	for i, index := range indices {
		budget := budgets[i]
		capacity := budget
		if capacity > maxReservoirPrealloc {
			capacity = maxReservoirPrealloc
		}
		e.samples[index] = reservoir{
			budget:    budget,
			edges:     make([]edgePair, 0, capacity),
			neighbors: make(map[uint64]map[uint64]int),
		}
	}
	return e
}

func (e *Estimator) AddEdge(src, dst uint64) {
	_ = e.AddEdgeChecked(src, dst)
}

func (e *Estimator) AddEdgeChecked(src, dst uint64) error {
	if e.err != nil {
		return e.err
	}
	if src == dst {
		return nil
	}
	if err := e.checkLimits(src, dst); err != nil {
		e.err = err
		return err
	}
	next, err := IncrementEdgeCount(e.edges)
	if err != nil {
		e.err = err
		return err
	}
	e.edges = next
	headSrc, tailSrc := e.updateNode(src)
	if e.err != nil {
		return e.err
	}
	headDst, tailDst := e.updateNode(dst)
	if e.err != nil {
		return e.err
	}
	e.countTriangles(src, dst, headMainIndex, headAuxIndex, false)
	if e.err != nil {
		return e.err
	}
	e.countTriangles(src, dst, tailMainIndex, tailAuxIndex, true)
	if e.err != nil {
		return e.err
	}
	headMain := headSrc || headDst
	tailMain := tailSrc || tailDst
	if headMain {
		e.samples[headMainIndex].add(edgePair{src, dst}, e.rng)
	} else {
		e.samples[headAuxIndex].add(edgePair{src, dst}, e.rng)
	}
	if tailMain {
		e.samples[tailMainIndex].add(edgePair{src, dst}, e.rng)
	} else {
		e.samples[tailAuxIndex].add(edgePair{src, dst}, e.rng)
	}
	return nil
}

func (e *Estimator) Err() error {
	return e.err
}

func (e *Estimator) Stats() Stats {
	return Stats{
		HeadNodes:     len(e.headDegrees),
		TailNodes:     len(e.tailCounts),
		HeadTriangles: len(e.headTriangles),
		TailTriangles: len(e.tailTriangles),
		BudgetEdges:   sumBudgets([4]int{e.samples[0].budget, e.samples[1].budget, e.samples[2].budget, e.samples[3].budget}),
		Edges:         e.edges,
	}
}

func IncrementEdgeCount(count uint64) (uint64, error) {
	if count == ^uint64(0) {
		return count, ErrEdgesOverflow
	}
	return count + 1, nil
}

func applyDefaults(cfg Config) Config {
	if cfg.MaxTrackedNodes == 0 {
		cfg.MaxTrackedNodes = DefaultMaxTrackedNodes
	}
	if cfg.MaxBudgetEdges == 0 {
		cfg.MaxBudgetEdges = DefaultMaxBudgetEdges
	}
	if cfg.MaxDegree == 0 {
		cfg.MaxDegree = DefaultMaxDegree
	}
	return cfg
}

func reservoirBudgets(cfg Config, hint uint64) [4]int {
	fractions := [4]float64{cfg.HeadMain, cfg.HeadAux, cfg.TailMain, cfg.TailAux}
	limit := cfg.MaxBudgetEdges
	if limit < 0 {
		return [4]int{}
	}
	var budgets [4]int
	total := uint64(0)
	for i, fraction := range fractions {
		budget := budgetEdges(fraction, hint)
		if budget <= 0 {
			continue
		}
		if limit > 0 && budget > limit {
			budget = limit
		}
		budgets[i] = budget
		total = saturatingAddUint64(total, uint64(budget))
	}
	if limit > 0 && total > uint64(limit) {
		scale := float64(limit) / float64(total)
		for i := range budgets {
			if budgets[i] == 0 {
				continue
			}
			scaled := int(math.Floor(float64(budgets[i]) * scale))
			if scaled < 1 {
				scaled = 1
			}
			budgets[i] = scaled
		}
		for sum := sumBudgets(budgets); sum > uint64(limit); sum = sumBudgets(budgets) {
			largest := 0
			for i := range budgets {
				if budgets[i] > budgets[largest] {
					largest = i
				}
			}
			excess := sum - uint64(limit)
			remove := min(excess, uint64(budgets[largest]))
			budgets[largest] -= int(remove)
		}
	}
	return budgets
}

func saturatingAddUint64(a, b uint64) uint64 {
	if a > ^uint64(0)-b {
		return ^uint64(0)
	}
	return a + b
}

func sumBudgets(budgets [4]int) uint64 {
	total := uint64(0)
	for _, budget := range budgets {
		total = saturatingAddUint64(total, uint64(budget))
	}
	return total
}

func (e *Estimator) checkLimits(src, dst uint64) error {
	for _, pair := range [2][2]uint64{{src, dst}, {dst, src}} {
		id, other := pair[0], pair[1]
		degree, tracked := e.headDegrees[id]
		newHead := !tracked && headAdmitted(id, e.cfg.PHead)
		if newHead && (len(e.headDegrees) >= e.cfg.MaxTrackedNodes || len(e.headTriangles) >= e.cfg.MaxTrackedNodes) {
			return ErrTrackedNodes
		}
		if _, ok := e.headTriangles[id]; !ok && len(e.headTriangles) >= e.cfg.MaxTrackedNodes {
			return ErrTrackedNodes
		}
		if _, ok := e.tailCounts[id]; !ok && len(e.tailCounts) >= e.cfg.MaxTrackedNodes {
			return ErrTrackedNodes
		}
		if _, ok := e.tailTriangles[id]; !ok && len(e.tailTriangles) >= e.cfg.MaxTrackedNodes {
			return ErrTrackedNodes
		}
		if tracked && degree >= e.cfg.MaxDegree {
			return ErrDegree
		}
		if count, ok := e.tailCounts[id]; ok && count >= e.cfg.MaxDegree {
			return ErrDegree
		}
		for i := range e.samples {
			neighbors := e.samples[i].neighbors[id]
			if _, ok := neighbors[other]; ok {
				continue
			}
			if uint64(len(neighbors)) >= e.cfg.MaxDegree {
				return ErrDegree
			}
		}
	}
	return nil
}

func (e *Estimator) Finish() Result {
	result := Result{
		Edges:       e.edges,
		Tau:         0,
		BudgetEdges: sumBudgets([4]int{e.samples[headMainIndex].budget, e.samples[headAuxIndex].budget, e.samples[tailMainIndex].budget, e.samples[tailAuxIndex].budget}),
	}
	result.Nodes = uint64(len(e.tailCounts))
	for id := range e.headDegrees {
		if _, ok := e.tailCounts[id]; !ok {
			result.Nodes++
		}
	}
	corrected := make(map[uint64]uint64, len(e.tailCounts))
	headCounts := make(map[uint64]int)
	maxDegree := uint64(0)
	for _, degree := range e.headDegrees {
		result.HeadNodes++
		if degree >= 2 {
			headCounts[degree]++
			if degree > maxDegree {
				maxDegree = degree
			}
		}
	}
	for id, count := range e.tailCounts {
		degree := invertCount(count, e.cfg.PTail)
		corrected[id] = degree
		if degree > maxDegree {
			maxDegree = degree
		}
		result.TailNodes++
	}
	for degree, count := range headCounts {
		if count >= e.cfg.TauMinNodes && degree > result.Tau {
			result.Tau = degree
		}
	}
	if maxDegree < 2 {
		return result
	}

	rng := rand.New(rand.NewPCG(e.cfg.Seed, e.cfg.Seed^0xbf58476d1ce4e5b9))
	for index := 1; index <= bits.Len64(maxDegree)-1; index++ {
		lower, upper := BinBounds(index)
		result.Bins = append(result.Bins, e.makeBin(index, lower, upper, result.Tau, corrected, rng))
	}
	return result
}

func (e *Estimator) updateNode(id uint64) (head, tail bool) {
	if headAdmitted(id, e.cfg.PHead) {
		if degree, ok := e.headDegrees[id]; ok {
			e.headDegrees[id] = degree + 1
		} else {
			if len(e.headDegrees) >= e.cfg.MaxTrackedNodes {
				e.err = ErrTrackedNodes
				return
			}
			e.headDegrees[id] = 1
		}
		head = true
	}
	if count, ok := e.tailCounts[id]; ok {
		e.tailCounts[id] = count + 1
		tail = true
	} else if e.rng.Float64() < e.cfg.PTail {
		if len(e.tailCounts) >= e.cfg.MaxTrackedNodes {
			e.err = ErrTrackedNodes
			return
		}
		e.tailCounts[id] = 1
		tail = true
	}
	return
}

func (e *Estimator) countTriangles(u, v uint64, mainIndex, auxIndex int, includeAuxAux bool) {
	main := &e.samples[mainIndex]
	aux := &e.samples[auxIndex]
	bothMain := firstProbability(main.budget, main.counter) * secondProbability(main.budget, main.counter)
	mixed := firstProbability(main.budget, main.counter) * firstProbability(aux.budget, aux.counter)
	bothAux := 0.0
	if includeAuxAux {
		bothAux = firstProbability(aux.budget, aux.counter) * secondProbability(aux.budget, aux.counter)
	}
	head := !includeAuxAux
	increment := func(w uint64, probability float64) {
		if probability <= 0 {
			return
		}
		weight := 1 / probability
		add := func(id uint64) {
			if head {
				if _, ok := e.headDegrees[id]; !ok {
					return
				}
				if _, ok := e.headTriangles[id]; !ok {
					if len(e.headTriangles) >= e.cfg.MaxTrackedNodes {
						e.err = ErrTrackedNodes
						return
					}
					e.headTriangles[id] = 0
				}
				e.headTriangles[id] += weight
				return
			}
			if _, ok := e.tailTriangles[id]; !ok {
				if len(e.tailTriangles) >= e.cfg.MaxTrackedNodes {
					e.err = ErrTrackedNodes
					return
				}
				e.tailTriangles[id] = 0
			}
			e.tailTriangles[id] += weight
		}
		add(u)
		add(v)
		add(w)
	}
	mainU := main.neighbors[u]
	mainV := main.neighbors[v]
	auxU := aux.neighbors[u]
	auxV := aux.neighbors[v]
	ids := sortedNeighbors(mainU, e.scratch)
	for _, w := range ids {
		if w == v {
			continue
		}
		if _, ok := mainV[w]; ok {
			increment(w, bothMain)
			continue
		}
		if _, ok := auxV[w]; ok {
			increment(w, mixed)
		}
	}
	e.scratch = ids[:0]
	ids = sortedNeighbors(auxU, e.scratch)
	for _, w := range ids {
		if w == v {
			continue
		}
		if _, ok := mainU[w]; ok {
			continue
		}
		if _, ok := mainV[w]; ok {
			increment(w, mixed)
			continue
		}
		if includeAuxAux {
			if _, ok := auxV[w]; ok {
				increment(w, bothAux)
			}
		}
	}
	e.scratch = ids[:0]
}

func sortedNeighbors(neighbors map[uint64]int, scratch []uint64) []uint64 {
	ids := scratch[:0]
	for id := range neighbors {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	return ids
}

func (e *Estimator) makeBin(index int, lower, upper, tau uint64, corrected map[uint64]uint64, rng *rand.Rand) Bin {
	bin := Bin{Lower: lower, Upper: upper}
	entries := make([]binEntry, 0)
	effectiveTau := tau
	if lower < tau && tau < upper {
		effectiveTau = upper
	}
	useHead := effectiveTau >= upper
	consider := func(id, degree uint64, triangles float64, head bool) {
		if degree < lower || degree >= upper || degree < 2 {
			return
		}
		if head {
			bin.HeadNodes++
		} else {
			bin.TailNodes++
		}
		wedges := float64(degree) * float64(degree-1) / 2
		if wedges <= 0 {
			return
		}
		entries = append(entries, binEntry{id: id, triangles: triangles, wedges: wedges, lcc: triangles / wedges})
	}
	if useHead {
		for id, degree := range e.headDegrees {
			consider(id, degree, e.headTriangles[id], true)
		}
	} else {
		for id := range e.tailCounts {
			consider(id, corrected[id], e.tailTriangles[id], false)
		}
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].id < entries[j].id })
	if len(entries) == 0 {
		return bin
	}

	var triangleSum, wedgeSum, lccSum float64
	for _, entry := range entries {
		triangleSum += entry.triangles
		wedgeSum += entry.wedges
		lccSum += entry.lcc
	}
	if wedgeSum <= 0 {
		return bin
	}
	bin.NDCC = lccSum / float64(len(entries))
	bin.WDCC = triangleSum / wedgeSum
	bin.NDCCTri = bootstrapInterval(entries, rng, false)
	bin.WDCCTri = bootstrapInterval(entries, rng, true)
	clampUnit(&bin.NDCC)
	clampUnit(&bin.WDCC)
	clampUnit(&bin.NDCCTri[0])
	clampUnit(&bin.NDCCTri[1])
	clampUnit(&bin.WDCCTri[0])
	clampUnit(&bin.WDCCTri[1])
	bin.Valid = true
	return bin
}

func (s *reservoir) add(pair edgePair, rng *rand.Rand) {
	s.counter++
	if s.budget <= 0 {
		return
	}
	if len(s.edges) < s.budget {
		s.edges = append(s.edges, pair)
		s.link(pair)
		return
	}
	if rng.Float64() >= float64(s.budget)/float64(s.counter) {
		return
	}
	index := int(rng.Uint64N(uint64(len(s.edges))))
	s.unlink(s.edges[index])
	s.edges[index] = pair
	s.link(pair)
}

func (s *reservoir) link(pair edgePair) {
	s.addNeighbor(pair.src, pair.dst)
	s.addNeighbor(pair.dst, pair.src)
}

func (s *reservoir) unlink(pair edgePair) {
	s.removeNeighbor(pair.src, pair.dst)
	s.removeNeighbor(pair.dst, pair.src)
}

func (s *reservoir) addNeighbor(node, neighbor uint64) {
	neighbors := s.neighbors[node]
	if neighbors == nil {
		neighbors = make(map[uint64]int)
		s.neighbors[node] = neighbors
	}
	neighbors[neighbor]++
}

func (s *reservoir) removeNeighbor(node, neighbor uint64) {
	neighbors := s.neighbors[node]
	if neighbors == nil {
		return
	}
	if neighbors[neighbor] <= 1 {
		delete(neighbors, neighbor)
	} else {
		neighbors[neighbor]--
	}
	if len(neighbors) == 0 {
		delete(s.neighbors, node)
	}
}

func budgetEdges(fraction float64, hint uint64) int {
	if fraction <= 0 || hint == 0 {
		return 0
	}
	scaled := fraction * float64(hint)
	if scaled < 1 {
		return 1
	}
	maxInt := uint64(^uint(0) >> 1)
	if scaled >= float64(maxInt) {
		return int(maxInt)
	}
	if scaled > float64(hint) {
		return int(hint)
	}
	return int(scaled)
}

func headAdmitted(id uint64, probability float64) bool {
	if probability <= 0 {
		return false
	}
	if probability >= 1 {
		return true
	}
	var hash uint64 = 14695981039346656037
	for i := range 8 {
		hash = (hash ^ ((id >> (8 * i)) & 0xff)) * 1099511628211
	}
	return float64(hash) < probability*math.Ldexp(1, 64)
}

func firstProbability(budget int, candidates uint64) float64 {
	if budget <= 0 || candidates == 0 {
		return 0
	}
	if candidates <= uint64(budget) {
		return 1
	}
	return float64(budget) / float64(candidates)
}

func secondProbability(budget int, candidates uint64) float64 {
	if budget < 2 || candidates == 0 {
		return 0
	}
	if candidates <= uint64(budget) || candidates == 1 {
		return 1
	}
	return float64(budget-1) / float64(candidates-1)
}

func invertCount(stored uint64, probability float64) uint64 {
	if probability <= 0 || stored == 0 {
		return 0
	}
	if probability >= 1 {
		return stored
	}
	extra := uint64(math.Ceil(1 / probability))
	lo := stored
	hi := stored + extra + 2
	if hi < lo {
		hi = ^uint64(0)
	}
	for lo <= hi {
		mid := lo + (hi-lo)/2
		value := int64(mid) - int64(loss(mid, probability))
		if value == int64(stored) {
			return mid
		}
		if value < int64(stored) {
			lo = mid + 1
		} else if mid == 0 {
			break
		} else {
			hi = mid - 1
		}
	}
	return stored
}

func loss(r uint64, probability float64) float64 {
	if probability <= 0 || probability >= 1 || r <= 1 {
		return 0
	}
	q := 1 - probability
	denominator := 1 - math.Pow(q, float64(r))
	if denominator <= 0 {
		return 0
	}
	value := (1-probability)/probability - float64(r)*math.Pow(q, float64(r))/denominator - 1e-9
	return math.Ceil(value)
}

func bootstrapInterval(entries []binEntry, rng *rand.Rand, ratio bool) [2]float64 {
	values := make([]float64, bootstraps)
	count := uint64(len(entries))
	for i := range values {
		var triangleSum, wedgeSum, lccSum float64
		for range count {
			entry := entries[rng.Uint64N(count)]
			triangleSum += entry.triangles
			wedgeSum += entry.wedges
			lccSum += entry.lcc
		}
		if ratio {
			values[i] = triangleSum / wedgeSum
		} else {
			values[i] = lccSum / float64(count)
		}
	}
	sort.Float64s(values)
	return [2]float64{values[int(0.025*float64(bootstraps))], values[int(0.975*float64(bootstraps))-1]}
}

func BinBounds(index int) (uint64, uint64) {
	lower := uint64(1) << uint(index)
	upper := ^uint64(0)
	if index+1 < 64 {
		upper = uint64(1) << uint(index+1)
	}
	return lower, upper
}

func clampUnit(value *float64) {
	if *value < 0 {
		*value = 0
	}
	if *value > 1 {
		*value = 1
	}
}
