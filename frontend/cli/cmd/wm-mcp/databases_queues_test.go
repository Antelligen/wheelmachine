package main

import "testing"

// A database's queues through wm-mcp (tools_databases_queues.go): listed, made or changed, dropped, and their messages put in,
// looked at, taken, done with and put back - each through the queue's own route, its name held to the rule its extension takes
// names by before it is put in one; what a tool sends of what it is not told is what the hosted server's sends.

func TestDatabaseToolsQueues(t *testing.T) {
	f, s, shop := dbFake(t)
	D := "/v1/databases/" + shop
	Q := D + "/queues/jobs"
	queue := `{"object":"queue","name":"jobs","unlogged":false,"length":0,"tries":3}`
	dropped := `{"dropped":"jobs","snapshot":"dbs_made_up","undo":"undo_change with snapshot dbs_made_up brings the database back to just before the drop"}`
	snapshot := map[string]string{"Wheelmachine-Snapshot": "dbs_made_up"}
	which := "say which queue: a small letter, then small letters, digits and _"
	runDatabaseCases(t, f, s, []dbCase{
		{tool: "list_queues", args: obj("database", shop),
			tell:  []dbTold{{"GET /v1/databases/{database_id}/queues", 200, `{"on":true,"object":"list","data":[{"name":"jobs","length":2,"oldest_s":30,"newest_s":5,"sent":9}]}`}},
			asked: []string{"GET " + D + "/queues"}},
		{tool: "list_queues", args: obj("database", "shop"),
			tell:  []dbTold{{"GET /v1/databases/{database_id}/queues", 200, `{"on":false,"object":"list","data":[]}`}},
			asked: []string{"GET /v1/databases?limit=200", "GET " + D + "/queues"}},
		{tool: "list_queues", args: obj(), refused: "say which database: its id (db_...) or its name"},

		// made, or its limit changed: unlogged always sent, tries and alert where they are said, a 0 and a false among them
		{tool: "create_queue", args: obj("database", shop, "queue", "jobs"),
			tell:  []dbTold{{"PUT /v1/databases/{database_id}/queues/{queue}", 200, queue}},
			asked: []string{"PUT " + Q + ` {"unlogged":false}`}},
		{tool: "create_queue", args: obj("database", shop, "queue", "jobs", "unlogged", true, "tries", 3, "alert", true),
			tell:  []dbTold{{"PUT /v1/databases/{database_id}/queues/{queue}", 200, queue}},
			asked: []string{"PUT " + Q + ` {"alert":true,"tries":3,"unlogged":true}`}},
		{tool: "create_queue", args: obj("database", shop, "queue", "jobs", "tries", 0, "alert", false),
			tell:  []dbTold{{"PUT /v1/databases/{database_id}/queues/{queue}", 200, queue}},
			asked: []string{"PUT " + Q + ` {"alert":false,"tries":0,"unlogged":false}`}},
		// and the function that does its messages, where it is said - '' among them, which takes the function off
		{tool: "create_queue", args: obj("database", shop, "queue", "jobs", "function", "do-jobs", "at_once", 10),
			tell:  []dbTold{{"PUT /v1/databases/{database_id}/queues/{queue}", 200, queue}},
			asked: []string{"PUT " + Q + ` {"at_once":10,"function":"do-jobs","unlogged":false}`}},
		{tool: "create_queue", args: obj("database", shop, "queue", "jobs", "function", ""),
			tell:  []dbTold{{"PUT /v1/databases/{database_id}/queues/{queue}", 200, queue}},
			asked: []string{"PUT " + Q + ` {"function":"","unlogged":false}`}},
		{tool: "create_queue", args: obj("database", shop, "queue", "Jobs"), refused: which},
		{tool: "create_queue", args: obj("database", shop, "queue", "jobs/x"), refused: which},
		{tool: "create_queue", args: obj("database", shop), refused: which},
		{tool: "create_queue", args: obj("queue", "jobs"), refused: "say which database: its id (db_...) or its name"},

		// dropped: answered in the tool's own words, whatever the route answers, with the snapshot it took first, which undoes it
		{tool: "drop_queue", args: obj("database", shop, "queue", "jobs"),
			tell:   []dbTold{{"DELETE /v1/databases/{database_id}/queues/{queue}", 204, ""}},
			header: snapshot,
			asked:  []string{"DELETE " + Q},
			want:   dropped},
		{tool: "drop_queue", args: obj("database", shop, "queue", "jobs"),
			tell:   []dbTold{{"DELETE /v1/databases/{database_id}/queues/{queue}", 200, `{"snapshot":"snap_made_up","dropped":true}`}},
			header: snapshot,
			asked:  []string{"DELETE " + Q},
			want:   dropped},
		{tool: "drop_queue", args: obj("database", shop, "queue", "1jobs"), refused: which},

		// messages put in: as they are given, unseen for no time unless delay_s says
		{tool: "send_to_queue", args: obj("database", shop, "queue", "jobs", "messages", []any{obj("to", "someone@example.com", "task", "mail"), "plain", 3}),
			tell:  []dbTold{{"POST /v1/databases/{database_id}/queues/{queue}/messages", 201, `{"queue":"jobs","ids":[1,2,3]}`}},
			asked: []string{"POST " + Q + `/messages {"delay_s":0,"messages":[{"task":"mail","to":"someone@example.com"},"plain",3]}`}},
		{tool: "send_to_queue", args: obj("database", shop, "queue", "jobs", "messages", []any{true}, "delay_s", 60),
			tell:  []dbTold{{"POST /v1/databases/{database_id}/queues/{queue}/messages", 201, `{"queue":"jobs","ids":[4]}`}},
			asked: []string{"POST " + Q + `/messages {"delay_s":60,"messages":[true]}`}},
		{tool: "send_to_queue", args: obj("database", shop, "queue", "", "messages", []any{1}), refused: which},

		// looked at, taken none: the limit and the archive in the query where they are said
		{tool: "peek_queue", args: obj("database", shop, "queue", "jobs"),
			tell:  []dbTold{{"GET /v1/databases/{database_id}/queues/{queue}/messages", 200, `{"object":"list","data":[{"id":1,"read_ct":0,"message":{"task":"mail"}}]}`}},
			asked: []string{"GET " + Q + "/messages"}},
		{tool: "peek_queue", args: obj("database", shop, "queue", "jobs_failed", "limit", 5, "archived", true),
			tell:  []dbTold{{"GET /v1/databases/{database_id}/queues/{queue}/messages", 200, `{"object":"list","data":[]}`}},
			asked: []string{"GET " + D + "/queues/jobs_failed/messages?archived=true&limit=5"}},

		// taken: the route's own limit and time hidden where none is said
		{tool: "read_queue", args: obj("database", shop, "queue", "jobs"),
			tell:  []dbTold{{"POST /v1/databases/{database_id}/queues/{queue}/read", 200, `{"object":"list","data":[{"id":1,"read_ct":1,"message":{"task":"mail"}}]}`}},
			asked: []string{"POST " + Q + "/read {}"}},
		{tool: "read_queue", args: obj("database", shop, "queue", "jobs", "limit", 10, "hide_s", 120),
			tell:  []dbTold{{"POST /v1/databases/{database_id}/queues/{queue}/read", 200, `{"object":"list","data":[]}`}},
			asked: []string{"POST " + Q + `/read {"hide_s":120,"limit":10}`}},

		// done with: deleted, or kept in the archive, and said so in the tool's own words
		{tool: "delete_queue_message", args: obj("database", shop, "queue", "jobs", "id", 7),
			tell:  []dbTold{{"DELETE /v1/databases/{database_id}/queues/{queue}/messages/{msg_id}", 204, ""}},
			asked: []string{"DELETE " + Q + "/messages/7"},
			want:  `{"deleted":7,"queue":"jobs"}`},
		{tool: "delete_queue_message", args: obj("database", shop, "queue", "jobs", "id", 7, "archive", true),
			tell:  []dbTold{{"DELETE /v1/databases/{database_id}/queues/{queue}/messages/{msg_id}", 204, ""}},
			asked: []string{"DELETE " + Q + "/messages/7?archive=true"},
			want:  `{"archived":7,"queue":"jobs"}`},
		{tool: "delete_queue_message", args: obj("database", shop, "queue", "jobs"), refused: "say which message: its id"},
		{tool: "delete_queue_message", args: obj("database", shop, "queue", "jobs", "id", -1), refused: "say which message: its id"},

		// put back: all the failed ones, or those whose ids are said
		{tool: "put_back_messages", args: obj("database", shop, "queue", "jobs"),
			tell:  []dbTold{{"POST /v1/databases/{database_id}/queues/{queue}/put-back", 200, `{"queue":"jobs","ids":[11,12],"failed_left":0}`}},
			asked: []string{"POST " + Q + "/put-back {}"}},
		{tool: "put_back_messages", args: obj("database", shop, "queue", "jobs", "ids", []int{4, 5}),
			tell:  []dbTold{{"POST /v1/databases/{database_id}/queues/{queue}/put-back", 200, `{"queue":"jobs","ids":[13,14],"failed_left":2}`}},
			asked: []string{"POST " + Q + `/put-back {"ids":[4,5]}`}},
		{tool: "put_back_messages", args: obj("database", shop, "queue", "jobs-x"), refused: which},
	})
}
