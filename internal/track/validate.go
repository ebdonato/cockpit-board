package track

import (
	"errors"
	"fmt"
	"math"
	"sort"
	"strings"

	"github.com/santhosh-tekuri/jsonschema/v6"
)

func formatSchemaErrors(err error) []ValidationError {
	var verr *jsonschema.ValidationError
	if errors.As(err, &verr) {
		var leaves []ValidationError
		collectSchemaLeafErrors(verr, &leaves)
		if len(leaves) > 0 {
			return leaves
		}
	}
	return []ValidationError{{
		Code:    "SCHEMA_VALIDATION_FAILED",
		Message: fmt.Sprintf("Arquivo de Pista inválido segundo o contrato JSON Schema: %v", err),
		Element: "schema",
	}}
}

func collectSchemaLeafErrors(ve *jsonschema.ValidationError, out *[]ValidationError) {
	if len(ve.Causes) == 0 {
		loc := "/" + strings.Join(ve.InstanceLocation, "/")
		if loc == "/" {
			loc = "root"
		}
		*out = append(*out, ValidationError{
			Code:    "SCHEMA_VALIDATION_FAILED",
			Message: fmt.Sprintf("Contrato JSON Schema violado em %s: %v", loc, ve.ErrorKind),
			Element: loc,
		})
		return
	}
	for _, cause := range ve.Causes {
		collectSchemaLeafErrors(cause, out)
	}
}

func coordPtr(h HexCoord) *HexCoord {
	cp := h
	return &cp
}

func validateAndDerive(def *Definition) (Derived, []ValidationError) {
	var errs []ValidationError

	derived := Derived{
		Progress:            make(map[HexCoord]float64, len(def.Cells)),
		Sectors:             make(map[HexCoord]Sector, len(def.Cells)),
		WeatherThresholds:   make(map[int]float64, 6),
		CellIndex:           make(map[HexCoord]Cell, len(def.Cells)),
		BarrierSet:          make(map[EdgeKey]struct{}, len(def.Barriers)),
		FinishEdgeSet:       make(map[DirectedEdge]struct{}, len(def.FinishEdges)),
		FinishUndirectedSet: make(map[EdgeKey]struct{}, len(def.FinishEdges)),
		WeatherPointByCell:  make(map[HexCoord]int),
		GridByPosition:      make(map[int]GridSlot, 6),
	}

	if len(def.Cells) > MaxCells {
		errs = append(errs, ValidationError{
			Code:    "TOO_MANY_CELLS",
			Message: fmt.Sprintf("A Pista possui %d Casas, acima do limite máximo de %d Casas.", len(def.Cells), MaxCells),
			Element: "cells",
		})
	}

	// 1. Validate cells: no duplicates, oil only on track, collect pit cells.
	var pitCells []HexCoord
	for i, c := range def.Cells {
		hc := HexCoord{Q: c.Q, R: c.R}
		if _, exists := derived.CellIndex[hc]; exists {
			errs = append(errs, ValidationError{
				Code:    "DUPLICATE_CELL",
				Message: fmt.Sprintf("Casa duplicada na coordenada (%d, %d).", c.Q, c.R),
				Coord:   coordPtr(hc),
				Element: fmt.Sprintf("cells[%d]", i),
			})
			continue
		}
		if c.Surface == "pit" && c.Oil {
			errs = append(errs, ValidationError{
				Code:    "OIL_ON_PIT",
				Message: fmt.Sprintf("Mancha de Óleo não é permitida em Casa dos Boxes (%d, %d).", c.Q, c.R),
				Coord:   coordPtr(hc),
				Element: fmt.Sprintf("cells[%d]", i),
			})
		}
		derived.CellIndex[hc] = c
		if c.Surface == "pit" {
			pitCells = append(pitCells, hc)
		}
	}

	// 2. Validate barriers (Muros).
	for i, b := range def.Barriers {
		elem := fmt.Sprintf("barriers[%d]", i)
		_, okA := derived.CellIndex[b.A]
		_, okB := derived.CellIndex[b.B]
		if !okA {
			errs = append(errs, ValidationError{
				Code:    "BARRIER_CELL_NOT_FOUND",
				Message: fmt.Sprintf("Muro referencia Casa inexistente (%d, %d).", b.A.Q, b.A.R),
				Coord:   coordPtr(b.A),
				Element: elem,
			})
		}
		if !okB {
			errs = append(errs, ValidationError{
				Code:    "BARRIER_CELL_NOT_FOUND",
				Message: fmt.Sprintf("Muro referencia Casa inexistente (%d, %d).", b.B.Q, b.B.R),
				Coord:   coordPtr(b.B),
				Element: elem,
			})
		}
		if !AreAdjacent(b.A, b.B) {
			errs = append(errs, ValidationError{
				Code:    "BARRIER_NOT_ADJACENT",
				Message: fmt.Sprintf("Muro entre (%d, %d) e (%d, %d) exige Casas adjacentes.", b.A.Q, b.A.R, b.B.Q, b.B.R),
				Coord:   coordPtr(b.A),
				Element: elem,
			})
			continue
		}
		if okA && okB {
			ek := NewEdgeKey(b.A, b.B)
			if _, dup := derived.BarrierSet[ek]; dup {
				errs = append(errs, ValidationError{
					Code:    "DUPLICATE_BARRIER",
					Message: fmt.Sprintf("Muro duplicado entre (%d, %d) e (%d, %d).", b.A.Q, b.A.R, b.B.Q, b.B.R),
					Coord:   coordPtr(b.A),
					Element: elem,
				})
			} else {
				derived.BarrierSet[ek] = struct{}{}
			}
		}
	}

	// 3. Validate finishEdges (Linha de Chegada).
	finishFromSet := make(map[HexCoord]struct{}, len(def.FinishEdges))
	finishToSet := make(map[HexCoord]struct{}, len(def.FinishEdges))
	for i, fe := range def.FinishEdges {
		elem := fmt.Sprintf("finishEdges[%d]", i)
		_, okFrom := derived.CellIndex[fe.From]
		_, okTo := derived.CellIndex[fe.To]
		if !okFrom {
			errs = append(errs, ValidationError{
				Code:    "FINISH_EDGE_CELL_NOT_FOUND",
				Message: fmt.Sprintf("Linha de Chegada referencia Casa de origem inexistente (%d, %d).", fe.From.Q, fe.From.R),
				Coord:   coordPtr(fe.From),
				Element: elem,
			})
		}
		if !okTo {
			errs = append(errs, ValidationError{
				Code:    "FINISH_EDGE_CELL_NOT_FOUND",
				Message: fmt.Sprintf("Linha de Chegada referencia Casa de destino inexistente (%d, %d).", fe.To.Q, fe.To.R),
				Coord:   coordPtr(fe.To),
				Element: elem,
			})
		}
		if !AreAdjacent(fe.From, fe.To) {
			errs = append(errs, ValidationError{
				Code:    "FINISH_EDGE_NOT_ADJACENT",
				Message: fmt.Sprintf("Segmento da Linha de Chegada entre (%d, %d) e (%d, %d) exige Casas adjacentes.", fe.From.Q, fe.From.R, fe.To.Q, fe.To.R),
				Coord:   coordPtr(fe.From),
				Element: elem,
			})
			continue
		}
		if okFrom && okTo {
			ek := NewEdgeKey(fe.From, fe.To)
			if _, dup := derived.FinishUndirectedSet[ek]; dup {
				errs = append(errs, ValidationError{
					Code:    "DUPLICATE_FINISH_EDGE",
					Message: fmt.Sprintf("Segmento duplicado da Linha de Chegada entre (%d, %d) e (%d, %d).", fe.From.Q, fe.From.R, fe.To.Q, fe.To.R),
					Coord:   coordPtr(fe.From),
					Element: elem,
				})
				continue
			}
			if _, hasWall := derived.BarrierSet[ek]; hasWall {
				errs = append(errs, ValidationError{
					Code:    "BARRIER_ON_FINISH_EDGE",
					Message: fmt.Sprintf("Não é permitido colocar Muro sobre a Linha de Chegada entre (%d, %d) e (%d, %d).", fe.From.Q, fe.From.R, fe.To.Q, fe.To.R),
					Coord:   coordPtr(fe.From),
					Element: elem,
				})
			}
			derived.FinishUndirectedSet[ek] = struct{}{}
			derived.FinishEdgeSet[fe] = struct{}{}
			finishFromSet[fe.From] = struct{}{}
			finishToSet[fe.To] = struct{}{}
		}
	}

	// Check finishEdges.from and finishEdges.to are disjoint.
	for h := range finishFromSet {
		if _, overlap := finishToSet[h]; overlap {
			errs = append(errs, ValidationError{
				Code:    "FINISH_EDGES_OVERLAP",
				Message: fmt.Sprintf("A Casa (%d, %d) aparece simultaneamente em finishEdges.from e finishEdges.to; os conjuntos devem ser disjuntos.", h.Q, h.R),
				Coord:   coordPtr(h),
				Element: "finishEdges",
			})
		}
	}

	// 4. Validate Grid slots (static checks; progress >= 0.5 checked after BFS).
	seenGridPos := make(map[int]bool, 6)
	seenGridCell := make(map[HexCoord]bool, 6)
	var firstValidGrid *HexCoord
	for i, slot := range def.Grid {
		elem := fmt.Sprintf("grid[%d]", i)
		hc := HexCoord{Q: slot.Q, R: slot.R}
		if slot.Position < 1 || slot.Position > 6 || seenGridPos[slot.Position] {
			errs = append(errs, ValidationError{
				Code:    "INVALID_GRID_POSITIONS",
				Message: fmt.Sprintf("Posição de grid %d inválida ou duplicada; são exigidas as 6 posições distintas de 1 a 6.", slot.Position),
				Coord:   coordPtr(hc),
				Element: elem,
			})
		} else {
			seenGridPos[slot.Position] = true
			derived.GridByPosition[slot.Position] = slot
		}
		if seenGridCell[hc] {
			errs = append(errs, ValidationError{
				Code:    "DUPLICATE_GRID_CELL",
				Message: fmt.Sprintf("Mais de uma posição de grid ocupa a Casa (%d, %d).", hc.Q, hc.R),
				Coord:   coordPtr(hc),
				Element: elem,
			})
		}
		seenGridCell[hc] = true

		cell, exists := derived.CellIndex[hc]
		if !exists || cell.Surface != "track" {
			errs = append(errs, ValidationError{
				Code:    "GRID_CELL_NOT_TRACK",
				Message: fmt.Sprintf("Posição %d do grid em (%d, %d) deve estar em uma Casa de asfalto.", slot.Position, hc.Q, hc.R),
				Coord:   coordPtr(hc),
				Element: elem,
			})
		} else {
			if firstValidGrid == nil {
				firstValidGrid = coordPtr(hc)
			}
			// Check 1st step does not land in Brita or cross a Muro.
			if slot.Direction >= 0 && slot.Direction <= 5 {
				next := Step(hc, slot.Direction)
				if _, nextExists := derived.CellIndex[next]; !nextExists || hasKey(derived.BarrierSet, NewEdgeKey(hc, next)) {
					errs = append(errs, ValidationError{
						Code:    "GRID_FIRST_STEP_GRAVEL",
						Message: fmt.Sprintf("O 1º passo da posição %d do grid em (%d, %d) na direção %d cai na Brita ou encontra um Muro.", slot.Position, hc.Q, hc.R, slot.Direction),
						Coord:   coordPtr(hc),
						Element: elem,
					})
				}
			}
		}

		if _, onTo := finishToSet[hc]; onTo {
			errs = append(errs, ValidationError{
				Code:    "GRID_ON_FINISH_TO",
				Message: fmt.Sprintf("Posição %d do grid em (%d, %d) não pode ficar em finishEdges.to (após a Linha de Chegada).", slot.Position, hc.Q, hc.R),
				Coord:   coordPtr(hc),
				Element: elem,
			})
		}
	}
	for pos := 1; pos <= 6; pos++ {
		if !seenGridPos[pos] {
			errs = append(errs, ValidationError{
				Code:    "INVALID_GRID_POSITIONS",
				Message: fmt.Sprintf("Posição %d do grid ausente; são exigidas as 6 posições distintas de 1 a 6.", pos),
				Element: "grid",
			})
		}
	}

	// 5. Validate Weather Points (Pontos Meteorológicos 1..6).
	seenWPNum := make(map[int]bool, 6)
	for i, wp := range def.WeatherPoints {
		elem := fmt.Sprintf("weatherPoints[%d]", i)
		if wp.Number < 1 || wp.Number > 6 || seenWPNum[wp.Number] {
			errs = append(errs, ValidationError{
				Code:    "INVALID_WEATHER_POINT_NUMBERS",
				Message: fmt.Sprintf("Ponto Meteorológico #%d inválido ou duplicado; são exigidos os 6 pontos numerados de 1 a 6.", wp.Number),
				Element: elem,
			})
		} else {
			seenWPNum[wp.Number] = true
		}
		for j, h := range wp.Hexes {
			c, exists := derived.CellIndex[h]
			if !exists || c.Surface != "track" {
				errs = append(errs, ValidationError{
					Code:    "WEATHER_POINT_NOT_TRACK",
					Message: fmt.Sprintf("Casa (%d, %d) do Ponto Meteorológico #%d deve ser de asfalto.", h.Q, h.R, wp.Number),
					Coord:   coordPtr(h),
					Element: fmt.Sprintf("%s.hexes[%d]", elem, j),
				})
				continue
			}
			if prevWP, dup := derived.WeatherPointByCell[h]; dup {
				errs = append(errs, ValidationError{
					Code:    "DUPLICATE_WEATHER_POINT_HEX",
					Message: fmt.Sprintf("Casa (%d, %d) está duplicada entre o Ponto Meteorológico #%d e o Ponto Meteorológico #%d.", h.Q, h.R, prevWP, wp.Number),
					Coord:   coordPtr(h),
					Element: fmt.Sprintf("%s.hexes[%d]", elem, j),
				})
			} else {
				derived.WeatherPointByCell[h] = wp.Number
			}
		}
	}
	for num := 1; num <= 6; num++ {
		if !seenWPNum[num] {
			errs = append(errs, ValidationError{
				Code:    "INVALID_WEATHER_POINT_NUMBERS",
				Message: fmt.Sprintf("Ponto Meteorológico #%d ausente; são exigidos os 6 pontos numerados de 1 a 6.", num),
				Element: "weatherPoints",
			})
		}
	}
	if def.RestartCutoffWeatherPoint < 1 || def.RestartCutoffWeatherPoint > 6 || !seenWPNum[def.RestartCutoffWeatherPoint] {
		errs = append(errs, ValidationError{
			Code:    "INVALID_RESTART_CUTOFF",
			Message: fmt.Sprintf("restartCutoffWeatherPoint (%d) deve referenciar um Ponto Meteorológico válido de 1 a 6.", def.RestartCutoffWeatherPoint),
			Element: "restartCutoffWeatherPoint",
		})
	}

	// 6. Validate Boxes (pit cells): at least 1, single contiguous component, >= 2 open edges to asphalt.
	if len(pitCells) == 0 {
		errs = append(errs, ValidationError{
			Code:    "NO_PIT_CELLS",
			Message: "A Pista deve possuir área de Boxes (ao menos 1 Casa com surface \"pit\").",
			Element: "cells",
		})
	} else {
		pitVisited := bfsRegion(pitCells[0], func(u, v HexCoord) bool {
			c, ok := derived.CellIndex[v]
			return ok && c.Surface == "pit" && !hasKey(derived.BarrierSet, NewEdgeKey(u, v))
		})
		if len(pitVisited) < len(pitCells) {
			var sample HexCoord
			for _, pc := range pitCells {
				if _, ok := pitVisited[pc]; !ok {
					sample = pc
					break
				}
			}
			errs = append(errs, ValidationError{
				Code:    "PIT_NOT_CONTIGUOUS",
				Message: fmt.Sprintf("Os Boxes devem formar um único componente contíguo (Casa (%d, %d) está desconectada dos demais Boxes).", sample.Q, sample.R),
				Coord:   coordPtr(sample),
				Element: "cells",
			})
		}

		openPitEdges := 0
		for _, pc := range pitCells {
			for d := 0; d < 6; d++ {
				nb := Step(pc, d)
				c, ok := derived.CellIndex[nb]
				if ok && c.Surface == "track" && !hasKey(derived.BarrierSet, NewEdgeKey(pc, nb)) {
					openPitEdges++
				}
			}
		}
		if openPitEdges < 2 {
			errs = append(errs, ValidationError{
				Code:    "PIT_INSUFFICIENT_OPEN_EDGES",
				Message: fmt.Sprintf("Os Boxes possuem apenas %d aresta(s) aberta(s) para o asfalto; são exigidas pelo menos 2 (entrada e saída).", openPitEdges),
				Coord:   coordPtr(pitCells[0]),
				Element: "cells",
			})
		}
	}

	// 7. Full playable graph G_play connectivity from grid.
	if firstValidGrid != nil && len(derived.CellIndex) > 0 {
		playVisited := bfsRegion(*firstValidGrid, func(u, v HexCoord) bool {
			_, ok := derived.CellIndex[v]
			return ok && !hasKey(derived.BarrierSet, NewEdgeKey(u, v))
		})
		if len(playVisited) < len(derived.CellIndex) {
			var unreachable []HexCoord
			for hc := range derived.CellIndex {
				if _, ok := playVisited[hc]; !ok {
					unreachable = append(unreachable, hc)
				}
			}
			sortCoords(unreachable)
			errs = append(errs, ValidationError{
				Code:    "TRACK_DISCONNECTED",
				Message: fmt.Sprintf("O traçado não é totalmente conexo a partir do grid: %d Casa(s) inalcançável(is) (ex.: (%d, %d)).", len(unreachable), unreachable[0].Q, unreachable[0].R),
				Coord:   coordPtr(unreachable[0]),
				Element: "cells",
			})
		}
	}

	// 8. Cut graph G_cut (removing barriers and finishEdges): BFS d_start, d_end, complete cut, min lap >= 6, progress & sectors.
	if len(finishToSet) > 0 && len(finishFromSet) > 0 && len(derived.CellIndex) > 0 {
		canStepCut := func(u, v HexCoord) bool {
			if _, ok := derived.CellIndex[v]; !ok {
				return false
			}
			ek := NewEdgeKey(u, v)
			if hasKey(derived.BarrierSet, ek) {
				return false
			}
			if hasKey(derived.FinishUndirectedSet, ek) {
				return false
			}
			return true
		}

		dStart := multiSourceBFS(finishToSet, canStepCut)
		dEnd := multiSourceBFS(finishFromSet, canStepCut)

		var unreachedCut []HexCoord
		for hc := range derived.CellIndex {
			_, okS := dStart[hc]
			_, okE := dEnd[hc]
			if !okS || !okE {
				unreachedCut = append(unreachedCut, hc)
			}
		}
		if len(unreachedCut) > 0 {
			sortCoords(unreachedCut)
			errs = append(errs, ValidationError{
				Code:    "FINISH_EDGES_DISCONNECT_TRACK",
				Message: fmt.Sprintf("Após o corte da Linha de Chegada, %d Casa(s) ficaram desconectadas do percurso (ex.: (%d, %d)).", len(unreachedCut), unreachedCut[0].Q, unreachedCut[0].R),
				Coord:   coordPtr(unreachedCut[0]),
				Element: "finishEdges",
			})
		}

		// Minimum lap length: shortest path in G_cut from finishEdges.to to finishEdges.from + 1.
		minDist := math.MaxInt
		for h := range finishFromSet {
			if d, ok := dStart[h]; ok && d < minDist {
				minDist = d
			}
		}
		if minDist == math.MaxInt {
			errs = append(errs, ValidationError{
				Code:    "FINISH_EDGES_NO_LAP",
				Message: "Não existe percurso fechado conectando finishEdges.to de volta a finishEdges.from.",
				Element: "finishEdges",
			})
		} else {
			derived.MinLapLength = minDist + 1
			if derived.MinLapLength < MinLapCells {
				errs = append(errs, ValidationError{
					Code:    "LAP_TOO_SHORT",
					Message: fmt.Sprintf("Volta mínima de %d Casas é menor que o mínimo exigido de %d Casas (verifique se a Linha de Chegada forma um corte completo).", derived.MinLapLength, MinLapCells),
					Element: "finishEdges",
				})
			}
		}

		// Complete cut topological verification (winding-number cycle check around main infield Brita hole).
		if bypassErr := checkCompleteCut(derived.CellIndex, derived.BarrierSet, derived.FinishUndirectedSet, canStepCut); bypassErr != nil {
			errs = append(errs, *bypassErr)
		}

		// Compute deterministic progress(h) = d_start / (d_start + d_end) and anti-reverse sectors S0/S1/S2.
		for hc := range derived.CellIndex {
			ds, okS := dStart[hc]
			de, okE := dEnd[hc]
			if !okS || !okE {
				continue
			}
			var p float64
			if ds+de == 0 {
				p = 0
			} else {
				p = float64(ds) / float64(ds+de)
			}
			derived.Progress[hc] = p
			derived.Sectors[hc] = SectorForProgress(p)
		}

		// Verify grid slots are in approach zone (progress >= 0.5).
		for i, slot := range def.Grid {
			hc := HexCoord{Q: slot.Q, R: slot.R}
			if _, onTo := finishToSet[hc]; onTo {
				continue // already reported GRID_ON_FINISH_TO
			}
			if p, ok := derived.Progress[hc]; ok && p < 0.5 {
				errs = append(errs, ValidationError{
					Code:    "GRID_NOT_IN_APPROACH_ZONE",
					Message: fmt.Sprintf("Posição %d do grid em (%d, %d) está fora da zona de aproximação da Linha de Chegada (progress = %.2f < 0.50).", slot.Position, hc.Q, hc.R, p),
					Coord:   coordPtr(hc),
					Element: fmt.Sprintf("grid[%d]", i),
				})
			}
		}

		// Compute weather point thresholds: min(progress(h)) among each weather point's hexes.
		for _, wp := range def.WeatherPoints {
			if wp.Number < 1 || wp.Number > 6 {
				continue
			}
			minP := math.Inf(1)
			found := false
			for _, h := range wp.Hexes {
				if p, ok := derived.Progress[h]; ok {
					if p < minP {
						minP = p
						found = true
					}
				}
			}
			if found {
				derived.WeatherThresholds[wp.Number] = minP
			}
		}
	}

	return derived, errs
}

// checkCompleteCut verifies that removing barriers and finishEdges eliminates every cycle
// wrapping around the circuit's main infield hole (detecting uncut straight lanes and uncut parallel Boxes).
func checkCompleteCut(
	cells map[HexCoord]Cell,
	barriers map[EdgeKey]struct{},
	finishUndirected map[EdgeKey]struct{},
	canStepCut func(u, v HexCoord) bool,
) *ValidationError {
	innerHoleSample, hasInnerHole := findMainInfieldBritaHex(cells)
	if !hasInnerHole {
		// No infield Brita hexes (e.g., synthetic tight loop around a central barrier).
		// Check pit bypass directly: if pit cells bridge track cells on both sides without any finishEdge on pit.
		return nil
	}

	// Compute a non-grid-aligned reference point inside the infield Brita hole.
	px, py := axialToFlatPixel(innerHoleSample)
	py += 0.0137 // Irrational-like offset guarantees no hex center lies on y == py.

	// First verify the playable track actually wraps around this hole (i.e. it is a real circuit loop).
	canStepPlay := func(u, v HexCoord) bool {
		if _, ok := cells[v]; !ok {
			return false
		}
		return !hasKey(barriers, NewEdgeKey(u, v))
	}
	if !hasNonZeroWindingCycle(cells, canStepPlay, px, py) {
		return nil
	}

	// Now verify G_cut has ZERO cycles wrapping around the infield hole.
	if hasNonZeroWindingCycle(cells, canStepCut, px, py) {
		return &ValidationError{
			Code:    "FINISH_EDGES_INCOMPLETE_CUT",
			Message: "A Linha de Chegada (finishEdges) não forma um corte completo da Pista (incluindo a travessia virtual pelos Boxes): ainda é possível completar uma volta sem cruzar finishEdges.",
			Element: "finishEdges",
		}
	}
	return nil
}

func findMainInfieldBritaHex(cells map[HexCoord]Cell) (HexCoord, bool) {
	if len(cells) == 0 {
		return HexCoord{}, false
	}
	minQ, maxQ := math.MaxInt, math.MinInt
	minR, maxR := math.MaxInt, math.MinInt
	for hc := range cells {
		if hc.Q < minQ {
			minQ = hc.Q
		}
		if hc.Q > maxQ {
			maxQ = hc.Q
		}
		if hc.R < minR {
			minR = hc.R
		}
		if hc.R > maxR {
			maxR = hc.R
		}
	}
	minQ--
	maxQ++
	minR--
	maxR++

	visited := make(map[HexCoord]bool)
	bestSize := 0
	var bestSample HexCoord

	for q := minQ; q <= maxQ; q++ {
		for r := minR; r <= maxR; r++ {
			start := HexCoord{Q: q, R: r}
			if _, isCell := cells[start]; isCell || visited[start] {
				continue
			}
			queue := []HexCoord{start}
			visited[start] = true
			touchesBorder := false
			compSize := 0
			sample := start

			for head := 0; head < len(queue); head++ {
				cur := queue[head]
				compSize++
				if cur.Q == minQ || cur.Q == maxQ || cur.R == minR || cur.R == maxR {
					touchesBorder = true
				}
				for d := 0; d < 6; d++ {
					nb := Step(cur, d)
					if nb.Q < minQ || nb.Q > maxQ || nb.R < minR || nb.R > maxR {
						continue
					}
					if _, isCell := cells[nb]; isCell || visited[nb] {
						continue
					}
					visited[nb] = true
					queue = append(queue, nb)
				}
			}

			if !touchesBorder && compSize > bestSize {
				bestSize = compSize
				bestSample = sample
			}
		}
	}

	return bestSample, bestSize > 0
}

func axialToFlatPixel(h HexCoord) (float64, float64) {
	x := 1.5 * float64(h.Q)
	y := (math.Sqrt(3)/2.0)*float64(h.Q) + math.Sqrt(3)*float64(h.R)
	return x, y
}

// rayCross returns +1 if segment u->v crosses horizontal ray (x > px, y = py) upward,
// -1 if downward, and 0 otherwise.
func rayCross(u, v HexCoord, px, py float64) int {
	x1, y1 := axialToFlatPixel(u)
	x2, y2 := axialToFlatPixel(v)
	if y1 < py && y2 > py {
		xi := x1 + (py-y1)*(x2-x1)/(y2-y1)
		if xi > px {
			return 1
		}
	} else if y1 > py && y2 < py {
		xi := x1 + (py-y1)*(x2-x1)/(y2-y1)
		if xi > px {
			return -1
		}
	}
	return 0
}

// hasNonZeroWindingCycle returns true iff the graph induced by canStep contains any cycle
// with non-zero winding number around point (px, py).
func hasNonZeroWindingCycle(cells map[HexCoord]Cell, canStep func(u, v HexCoord) bool, px, py float64) bool {
	coords := make([]HexCoord, 0, len(cells))
	for hc := range cells {
		coords = append(coords, hc)
	}
	sortCoords(coords)

	winding := make(map[HexCoord]int, len(cells))
	for _, root := range coords {
		if _, seen := winding[root]; seen {
			continue
		}
		winding[root] = 0
		queue := []HexCoord{root}
		for head := 0; head < len(queue); head++ {
			u := queue[head]
			wu := winding[u]
			for d := 0; d < 6; d++ {
				v := Step(u, d)
				if !canStep(u, v) {
					continue
				}
				c := rayCross(u, v, px, py)
				if wv, seen := winding[v]; !seen {
					winding[v] = wu + c
					queue = append(queue, v)
				} else if wu+c != wv {
					return true
				}
			}
		}
	}
	return false
}

func bfsRegion(start HexCoord, canStep func(u, v HexCoord) bool) map[HexCoord]struct{} {
	visited := map[HexCoord]struct{}{start: {}}
	queue := []HexCoord{start}
	for head := 0; head < len(queue); head++ {
		u := queue[head]
		for d := 0; d < 6; d++ {
			v := Step(u, d)
			if _, seen := visited[v]; seen {
				continue
			}
			if !canStep(u, v) {
				continue
			}
			visited[v] = struct{}{}
			queue = append(queue, v)
		}
	}
	return visited
}

func multiSourceBFS(sources map[HexCoord]struct{}, canStep func(u, v HexCoord) bool) map[HexCoord]int {
	dist := make(map[HexCoord]int, len(sources)*4)
	queue := make([]HexCoord, 0, len(sources)*4)
	sorted := make([]HexCoord, 0, len(sources))
	for s := range sources {
		sorted = append(sorted, s)
	}
	sortCoords(sorted)
	for _, s := range sorted {
		dist[s] = 0
		queue = append(queue, s)
	}
	for head := 0; head < len(queue); head++ {
		u := queue[head]
		du := dist[u]
		for d := 0; d < 6; d++ {
			v := Step(u, d)
			if _, seen := dist[v]; seen {
				continue
			}
			if !canStep(u, v) {
				continue
			}
			dist[v] = du + 1
			queue = append(queue, v)
		}
	}
	return dist
}

func hasKey[K comparable, V any](m map[K]V, k K) bool {
	_, ok := m[k]
	return ok
}

func sortCoords(coords []HexCoord) {
	sort.Slice(coords, func(i, j int) bool {
		if coords[i].Q != coords[j].Q {
			return coords[i].Q < coords[j].Q
		}
		return coords[i].R < coords[j].R
	})
}
