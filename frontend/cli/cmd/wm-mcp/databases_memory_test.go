package main

import "testing"

// What an agent remembers in the person's own database (tools_databases_memory.go): a memory kept with what was given of it -
// tags none, meta null and a blank query each left out, as the hosted server leaves them - recalled by words, meaning or both,
// listed a page at a time (a page of none answered as an empty list), and forgotten by its id or by a tag, one of the two.
func TestDatabaseToolsMemory(t *testing.T) {
	f, s, shop := dbFake(t)
	D := "/v1/databases/" + shop
	memory := `{"object":"memory","id":"mem_00000000000000000000000001","text":"Ships on Fridays <b> & é","tags":["shipping"],"meta":{"by":"ops"},` +
		`"made_by":"agent","created_at":"2026-12-05T10:00:00Z"}`
	recalled := `{"object":"list","data":[{"id":"mem_00000000000000000000000001","text":"Ships on Fridays","score":0.92,"by":"both"}]}`
	page := `{"object":"list","data":[{"id":"mem_00000000000000000000000001","text":"Ships on Fridays","tags":["shipping"]}],` +
		`"next":"mem_00000000000000000000000001"}`
	forgotten := `{"object":"forgotten","forgotten":3,"note":"<b> & é"}`
	which := "say what to forget: a memory by its id, or every memory with a tag - one of the two"
	runDatabaseCases(t, f, s, []dbCase{
		{tool: "remember", args: obj("database", shop, "text", "Ships on Fridays <b> & é"),
			tell:  []dbTold{{"POST /v1/databases/{database_id}/memory", 201, memory}},
			asked: []string{"POST " + D + `/memory {"text":"Ships on Fridays <b> & é"}`}},
		{tool: "remember", args: obj("database", shop, "text", "Ships on Fridays", "tags", []string{"shipping", "ops"}, "meta", obj("by", "ops", "n", 2),
			"embedding", []float64{0.5, -1, 0.25}, "ttl_s", 3600),
			tell: []dbTold{{"POST /v1/databases/{database_id}/memory", 201, memory}},
			asked: []string{"POST " + D + `/memory {"embedding":[0.5,-1,0.25],"meta":{"by":"ops","n":2},"tags":["shipping","ops"],` +
				`"text":"Ships on Fridays","ttl_s":3600}`}},
		{tool: "remember", args: obj("database", "shop", "text", "Ships on Fridays", "tags", []string{}, "meta", nil),
			tell:  []dbTold{{"POST /v1/databases/{database_id}/memory", 201, memory}},
			asked: []string{"GET /v1/databases?limit=200", "POST " + D + `/memory {"text":"Ships on Fridays"}`}},
		{tool: "remember", args: obj("database", shop, "text", " "), refused: "give what to remember as text"},
		{tool: "remember", args: obj("text", "Ships on Fridays"), refused: "say which database: its id (db_...) or its name"},
		{tool: "recall", args: obj("database", shop, "query", "when do we ship?"),
			tell:  []dbTold{{"POST /v1/databases/{database_id}/memory/recall", 200, recalled}},
			asked: []string{"POST " + D + `/memory/recall {"query":"when do we ship?"}`}},
		{tool: "recall", args: obj("database", shop, "query", " ", "embedding", []float64{0.5, 1}, "tags", []string{"shipping"}, "limit", 5),
			tell:  []dbTold{{"POST /v1/databases/{database_id}/memory/recall", 200, recalled}},
			asked: []string{"POST " + D + `/memory/recall {"embedding":[0.5,1],"limit":5,"tags":["shipping"]}`}},
		{tool: "recall", args: obj("database", shop, "query", " "), refused: "give what to recall: a query, an embedding or both"},
		{tool: "recall", args: obj("query", "when do we ship?"), refused: "say which database: its id (db_...) or its name"},
		{tool: "list_memories", args: obj("database", shop),
			tell:  []dbTold{{"GET /v1/databases/{database_id}/memory", 200, `{"object":"list","data":null,"next":null}`}},
			asked: []string{"GET " + D + "/memory"},
			want:  `{"object":"list","data":[],"next":null}`},
		{tool: "list_memories", args: obj("database", shop, "tag", "shipping", "limit", 2, "after", "mem_00000000000000000000000002"),
			tell:  []dbTold{{"GET /v1/databases/{database_id}/memory", 200, page}},
			asked: []string{"GET " + D + "/memory?after=mem_00000000000000000000000002&limit=2&tag=shipping"}},
		{tool: "list_memories", args: obj("tag", "shipping"), refused: "say which database: its id (db_...) or its name"},
		{tool: "forget", args: obj("database", shop, "memory", "mem_00000000000000000000000001"),
			tell:  []dbTold{{"DELETE /v1/databases/{database_id}/memory/{memory_id}", 200, forgotten}},
			asked: []string{"DELETE " + D + "/memory/mem_00000000000000000000000001"}},
		{tool: "forget", args: obj("database", "shop", "tag", "old notes"),
			tell:  []dbTold{{"DELETE /v1/databases/{database_id}/memory", 200, forgotten}},
			asked: []string{"GET /v1/databases?limit=200", "DELETE " + D + "/memory?tag=old+notes"}},
		{tool: "forget", args: obj("database", shop), refused: which},
		{tool: "forget", args: obj("database", shop, "memory", "mem_00000000000000000000000001", "tag", "old notes"), refused: which},
		{tool: "forget", args: obj("database", shop, "memory", "a/b"), refused: `"a/b" is not a memory id`},
		{tool: "forget", args: obj("tag", "old notes"), refused: "say which database: its id (db_...) or its name"},
	})
}
