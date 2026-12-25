//go:build unit

package service

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

type probeFixtureObject map[string]any

func TestProbeResponsesContentBoundaries(t *testing.T) {
	part := func(text string) probeFixtureObject {
		return probeFixtureObject{"type": "output_text", "text": text, "annotations": []any{}}
	}
	item := func(id, status, phase string, texts ...string) probeFixtureObject {
		content := make([]probeFixtureObject, 0, len(texts))
		for _, text := range texts {
			content = append(content, part(text))
		}
		m := probeFixtureObject{"type": "message", "id": id, "role": "assistant", "status": status, "content": content}
		if phase != "" {
			m["phase"] = phase
		}
		return m
	}
	start := func() probeFixtureObject {
		return probeFixtureObject{"type": "response.created", "response": probeFixtureObject{"id": "resp_synthetic", "status": "in_progress", "output": []any{}}}
	}
	itemEvent := func(kind string, i int, m probeFixtureObject) probeFixtureObject {
		return probeFixtureObject{"type": "response.output_item." + kind, "output_index": i, "item": m}
	}
	fragment := func(kind, id string, output, content int, text string) probeFixtureObject {
		m := probeFixtureObject{"type": "response." + kind, "item_id": id, "output_index": output, "content_index": content}
		switch kind {
		case "content_part.added", "content_part.done":
			m["part"] = part(text)
		case "output_text.delta":
			m["delta"] = text
		case "output_text.done":
			m["text"] = text
		}
		return m
	}
	block := func(id string, output, content int, text string, deltas ...string) []probeFixtureObject {
		frames := []probeFixtureObject{fragment("content_part.added", id, output, content, "")}
		for _, delta := range deltas {
			frames = append(frames, fragment("output_text.delta", id, output, content, delta))
		}
		return append(frames, fragment("output_text.done", id, output, content, text), fragment("content_part.done", id, output, content, text))
	}
	terminal := func(text string, items ...probeFixtureObject) probeFixtureObject {
		return probeFixtureObject{"type": "response.completed", "response": probeFixtureObject{"id": "resp_synthetic", "status": "completed", "output": items, "output_text": text}}
	}
	const answerID = "msg_answer"
	const placeholderID = "msg_padding"
	const phase = "final_answer"
	twoBlocks := func(firstText, secondText, firstPhase string) []probeFixtureObject {
		frames := []probeFixtureObject{start(), itemEvent("added", 0, item(answerID, "in_progress", firstPhase))}
		frames = append(frames, block(answerID, 0, 0, firstText, firstText)...)
		frames = append(frames, block(answerID, 0, 1, secondText, secondText)...)
		complete := item(answerID, "completed", firstPhase, firstText, secondText)
		return append(frames, itemEvent("done", 0, complete), terminal(firstText+secondText, complete))
	}
	single := func(terminalText string) []probeFixtureObject {
		frames := []probeFixtureObject{start(), itemEvent("added", 0, item(answerID, "in_progress", phase))}
		frames = append(frames, block(answerID, 0, 0, "42", "4", "2")...)
		complete := item(answerID, "completed", phase, "42")
		return append(frames, itemEvent("done", 0, complete), terminal(terminalText, item(answerID, "completed", phase, terminalText)))
	}
	separate := []probeFixtureObject{start(), itemEvent("added", 0, item(placeholderID, "in_progress", ""))}
	separate = append(separate, block(placeholderID, 0, 0, "\n", "\n")...)
	padding := item(placeholderID, "completed", "", "\n")
	separate = append(separate, itemEvent("done", 0, padding), itemEvent("added", 1, item(answerID, "in_progress", phase)))
	separate = append(separate, block(answerID, 1, 0, "42", "42")...)
	complete := item(answerID, "completed", phase, "42")
	separate = append(separate, itemEvent("done", 1, complete), terminal("\n42", padding, complete))
	samePartLate := twoBlocks("\n", "42", phase)
	for _, frame := range samePartLate[6:10] {
		frame["content_index"] = 0
	}
	multi := func() []probeFixtureObject { return twoBlocks("", "42", phase) }
	change := func(index int, key string, value any) []probeFixtureObject {
		frames := multi()
		frames[index][key] = value
		return frames
	}
	insert := func(index int, frame probeFixtureObject) []probeFixtureObject {
		frames := multi()
		return append(append(append([]probeFixtureObject{}, frames[:index]...), frame), frames[index:]...)
	}
	snapshotOnly := multi()
	snapshotOnly = append(snapshotOnly[:7], snapshotOnly[8:]...)
	snapshotOnly = append(snapshotOnly[:3], snapshotOnly[4:]...)
	wrongItem := change(10, "item", item(answerID, "completed", phase, "", "24"))
	wrongTerminal := change(11, "response", terminal("24", item(answerID, "completed", phase, "", "24"))["response"])
	wrongSummary := change(11, "response", terminal("24", item(answerID, "completed", phase, "", "42"))["response"])
	partitionShift := twoBlocks("4", "2", phase)
	partitionShift[11]["response"] = terminal("42", item(answerID, "completed", phase, "42", ""))["response"]
	repeatedDone := fragment("output_text.done", answerID, 0, 1, "42")
	repeatedDone["sequence_number"] = 8
	absentBlockEvidence := append(multi()[:6], multi()[10:]...)
	restart := func() []probeFixtureObject {
		placeholder := start()
		placeholder["response"] = probeFixtureObject{"id": "resp_placeholder", "status": "in_progress", "output": []any{}}
		return append([]probeFixtureObject{placeholder, {"type": "response.output_text.delta", "delta": " "}}, multi()...)
	}
	withCommentary := func() []probeFixtureObject {
		frames := multi()
		comment := item("msg_commentary", "completed", "commentary", "fixture commentary")
		for _, frame := range frames[1:11] {
			frame["output_index"] = 1
		}
		answer := item(answerID, "completed", phase, "", "42")
		frames[11] = terminal("42", comment, answer)
		prefix := []probeFixtureObject{frames[0],
			itemEvent("added", 0, item("msg_commentary", "in_progress", "commentary")),
			fragment("output_text.delta", "msg_commentary", 0, 0, "fixture commentary"),
			itemEvent("done", 0, comment),
		}
		return append(prefix, frames[1:]...)
	}
	badCommentDone := withCommentary()
	badCommentDone[3]["item"] = item("msg_commentary", "completed", "commentary", "different")
	badCommentTerminal := withCommentary()
	badCommentTerminal[14] = terminal("42", item("msg_commentary", "completed", "commentary", "different"), item(answerID, "completed", phase, "", "42"))
	lateOldSnapshot := func(text string) []probeFixtureObject {
		return insert(10, fragment("content_part.done", answerID, 0, 0, text))
	}
	staleSequence := fragment("content_part.done", answerID, 0, 0, "")
	staleSequence["sequence_number"] = 3
	originalPartDone := fragment("content_part.done", answerID, 0, 0, "")
	originalPartDone["sequence_number"] = 5
	originalTextDone := fragment("output_text.done", answerID, 0, 0, "")
	originalTextDone["sequence_number"] = 4
	shiftedTextDone := fragment("output_text.done", answerID, 0, 1, "42")
	shiftedTextDone["sequence_number"] = 4
	changedPartDone := fragment("content_part.done", answerID, 0, 0, "different")
	changedPartDone["sequence_number"] = 5
	differentDoneType := fragment("output_text.done", answerID, 0, 0, "")
	differentDoneType["sequence_number"] = 5
	for _, tc := range []struct {
		name       string
		frames     []probeFixtureObject
		errorIndex int
		stage      string
		wantOutput string
		timing     bool
	}{
		{"approved placeholder restart then multiple parts", restart(), -1, "", "42", true},
		{"completed commentary then multiple parts", withCommentary(), -1, "", "42", true},
		{"commentary item snapshot conflict", badCommentDone, 9, "content_identity", "", false},
		{"commentary terminal snapshot conflict", badCommentTerminal, 14, "content_terminal", "", true},
		{"identical old part snapshot", lateOldSnapshot(""), -1, "", "42", true},
		{"old part done exact original frame", insert(10, originalPartDone), -1, "", "42", true},
		{"old text done exact original frame", insert(10, originalTextDone), -1, "", "42", true},
		{"old sequence changed snapshot", insert(10, changedPartDone), 10, "content_order", "", true},
		{"old sequence changed kind", insert(10, differentDoneType), 10, "content_order", "", true},
		{"old sequence changed position", insert(10, shiftedTextDone), 10, "content_order", "", true},
		{"conflicting old part snapshot", lateOldSnapshot("different"), 10, "content_snapshot", "", true},
		{"stale sequence on old part snapshot", insert(10, staleSequence), 10, "content_order", "", true},
		{"empty part then indexed answer", multi(), -1, "", "42", true},
		{"queued marker then indexed answer", multi(), -1, "", "42", true},
		{"exact duplicate text done and sequence", insert(9, repeatedDone), -1, "", "42", true},
		{"newline part then indexed answer", twoBlocks("\n", "42", phase), -1, "", "42", true},
		{"newline part then indexed answer without phase", twoBlocks("\n", "42", ""), -1, "", "42", true},
		{"multiple visible parts", twoBlocks("4", "2", phase), -1, "", "42", true},
		{"preserve internal newline", twoBlocks("4\n", "2", phase), -1, "", "4\n2", true},
		{"only indexed snapshots", snapshotOnly, -1, "", "42", true},
		{"same completed part reused", samePartLate, 7, "late_delta", "", false},
		{"independent blank message then final answer", separate, -1, "", "42", true},
		{"one part with 4 and 2", single("42"), -1, "", "42", true},
		{"single terminal truly contradicts done", single("24"), 8, "text_snapshot", "", true},
		{"wrong message identity", change(7, "item_id", "msg_other"), 7, "content_identity", "", false},
		{"wrong output index", change(7, "output_index", 1), 7, "content_identity", "", false},
		{"missing content index", change(7, "content_index", nil), 7, "content_identity", "", false},
		{"wrong response identity", change(7, "response_id", "resp_other"), 7, "response_id_conflict", "", false},
		{"part skipped", change(6, "content_index", 2), 6, "content_order", "", false},
		{"part out of bounds", change(6, "content_index", 64), 6, "content_identity", "", false},
		{"duplicate sequence number", change(7, "sequence_number", 6), 7, "content_order", "", false},
		{"identical duplicate part done", insert(10, fragment("content_part.done", answerID, 0, 1, "42")), -1, "", "42", true},
		{"conflicting duplicate part done", insert(10, fragment("content_part.done", answerID, 0, 1, "24")), 10, "content_snapshot", "", true},
		{"identical duplicate item done", insert(11, itemEvent("done", 0, item(answerID, "completed", phase, "", "42"))), -1, "", "42", true},
		{"late delta in active part", insert(10, fragment("output_text.delta", answerID, 0, 1, "4")), 10, "content_order", "", true},
		{"late delta in earlier part", insert(10, fragment("output_text.delta", answerID, 0, 0, "4")), 10, "content_order", "", true},
		{"conflicting part snapshot", change(8, "text", "24"), 8, "content_snapshot", "", true},
		{"conflicting item snapshot", wrongItem, 10, "content_item_done", "", true},
		{"conflicting terminal snapshot", wrongTerminal, 11, "content_terminal", "", true},
		{"conflicting terminal summary", wrongSummary, 11, "content_summary", "", true},
		{"same joined text but wrong terminal partition", partitionShift, 11, "content_terminal", "", true},
		{"terminal missing item done", append(multi()[:10], multi()[11]), 10, "content_terminal", "", true},
		{"full item cannot invent a part", absentBlockEvidence, 6, "content_item_done", "", false},
		{"refusal in a part", change(7, "refusal", "fixture"), 7, "content_identity", "", false},
		{"tool item", insert(7, itemEvent("added", 1, probeFixtureObject{"type": "function_call", "id": "fixture"})), 7, "content_identity", "", false},
		{"second assistant item", insert(7, itemEvent("added", 1, item("msg_other", "in_progress", phase))), 7, "content_identity", "", false},
		{"missing successful terminal", multi()[:11], -1, "incomplete", "", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var wire strings.Builder
			var serialized []openAICompatSSEFrame
			if tc.name == "queued marker then indexed answer" {
				for _, data := range []string{
					`{"type":"response.created","sequence_number":0,"response":{"id":"","status":"queued","output":[]}}`,
					`{"type":"response.queued","sequence_number":1,"response":{"id":"","status":"queued","output":[]}}`,
					`{"type":"response.audio.delta","sequence_number":2,"delta":"AAAAAAAAAAAAAAAA"}`,
				} {
					wire.WriteString(probeSSE(data))
					serialized = append(serialized, openAICompatSSEFrame{Data: data})
				}
			}
			for i, frame := range tc.frames {
				if _, exists := frame["response_id"]; !exists && frame["type"] != "response.created" && !(tc.name == "approved placeholder restart then multiple parts" && i == 1) {
					frame["response_id"] = "resp_synthetic"
				}
				if _, exists := frame["sequence_number"]; !exists {
					frame["sequence_number"] = i
				}
				data, err := json.Marshal(frame)
				if err != nil {
					t.Fatal(err)
				}
				kind := frame["type"].(string)
				serialized = append(serialized, openAICompatSSEFrame{EventType: kind, Data: string(data)})
				wire.WriteString("event: " + kind + "\ndata: " + string(data) + "\n\n")
			}
			obs := AccountProbeObservation{Format: "responses"}
			obs.readProbeResponse(context.Background(), time.Now(), openAITextTestTarget{credentials: &Account{}}, &http.Request{}, &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(wire.String()))})
			run := ProbeRun{Question: ProbeQuestion{Answer: "42"}}
			gradeProbe(&run, obs)
			wantStatus, wantReason := "passed", ""
			switch tc.stage {
			case "incomplete":
				wantStatus, wantReason = "unknown", "incomplete"
			case "response_id_conflict":
				wantStatus, wantReason = "error", tc.stage
			case "":
			default:
				wantStatus, wantReason = "error", "output_conflict"
			}
			if tc.wantOutput == "4\n2" {
				wantStatus = "incorrect"
			}
			if run.ErrorCode != wantReason || run.Status != wantStatus || run.Output != tc.wantOutput || (obs.FirstTokenMS != nil) != tc.timing {
				t.Fatalf("status=%s code=%s reason=%s ttft=%t output=%q", run.Status, obs.ErrorCode, run.ErrorCode, obs.FirstTokenMS != nil, run.Output)
			}
			stream := probeTextStream{started: time.Now()}
			seenError := -1
			for i, frame := range serialized {
				previousDone := stream.textDone
				done, code := stream.consume(frame)
				if code != "" {
					seenError = i
					t.Logf("first error sequence=%d event=%s previousDone=%t code=%s detail=%s ttft=%t", i, frame.EventType, previousDone, code, stream.detail, stream.first != nil)
				}
				if code != "" || done {
					break
				}
			}
			if wantReason == "output_conflict" && stream.conflictStage != tc.stage {
				t.Fatalf("stage=%s want=%s", stream.conflictStage, tc.stage)
			}
			if seenError != tc.errorIndex {
				t.Fatalf("first error sequence=%d want=%d", seenError, tc.errorIndex)
			}
			t.Logf("status=%s reason=%s ttft=%t output=%q", run.Status, run.ErrorCode, obs.FirstTokenMS != nil, run.Output)
		})
	}
}
