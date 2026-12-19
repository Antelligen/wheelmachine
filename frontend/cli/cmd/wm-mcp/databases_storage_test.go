package main

import (
	"strings"
	"testing"
)

// A database's file storage through wm-mcp (tools_databases_storage.go): its buckets, their files, a link to one file and how
// object storage clients reach them - each its route's own, sent what the hosted server sends, its answer given on as it came
// and a refusal in the API's words; a bucket's name and a file's held to the API's own rules before anything is asked.
func TestDatabaseToolsStorage(t *testing.T) {
	f, s, shop := dbFake(t)
	D := "/v1/databases/" + shop
	B := D + "/storage/buckets"
	photos := `{"name":"photos","id":"photos","public":false,"file_size_limit":null,"created_at":"2026-12-05T09:00:00Z"}`
	files := `{"object":"list","data":[{"name":"cats/<1> & \"é\".png","size":1024,"type":"image/png","updated_at":"2026-12-05T09:00:00Z"}],"more":false}`
	which := "say which bucket: 3 to 63 small letters, digits, '-', '_' or '.'"
	named := "name the bucket with 3 to 63 small letters, digits, '-', '_' or '.', beginning and ending with a letter or a digit"
	whole := "name is the file's whole path in the bucket: 1 to 1024 bytes, with no empty part"
	runDatabaseCases(t, f, s, []dbCase{
		{tool: "list_buckets", args: obj("database", shop),
			tell:  []dbTold{{"GET /v1/databases/{database_id}/storage/buckets", 200, `{"object":"list","data":[` + photos + `]}`}},
			asked: []string{"GET " + B}},
		{tool: "list_buckets", args: obj(), refused: "say which database: its id (db_...) or its name"},

		{tool: "create_bucket", args: obj("database", shop, "name", "photos"),
			tell:  []dbTold{{"POST /v1/databases/{database_id}/storage/buckets", 201, photos}},
			asked: []string{"POST " + B + ` {"name":"photos","public":false}`}},
		{tool: "create_bucket", args: obj("database", "shop", "name", "v1.assets_2", "public", true, "file_size_limit", 5242880),
			tell:  []dbTold{{"POST /v1/databases/{database_id}/storage/buckets", 201, `{"name":"v1.assets_2","public":true,"file_size_limit":5242880}`}},
			asked: []string{"GET /v1/databases?limit=200", "POST " + B + ` {"file_size_limit":5242880,"name":"v1.assets_2","public":true}`}},
		{tool: "create_bucket", args: obj("database", shop, "name", "Photos"), refused: named},
		{tool: "create_bucket", args: obj("database", shop, "name", "a..b"), refused: named},
		{tool: "create_bucket", args: obj("database", shop, "name", "-ab"), refused: named},

		{tool: "change_bucket", args: obj("database", shop, "bucket", "photos", "public", true),
			tell:  []dbTold{{"PATCH /v1/databases/{database_id}/storage/buckets/{bucket}", 200, `{"name":"photos","id":"photos","public":true,"file_size_limit":null}`}},
			asked: []string{"PATCH " + B + `/photos {"public":true}`}},
		// (0 puts the plan's own largest file back: the route takes null for it)
		{tool: "change_bucket", args: obj("database", shop, "bucket", "photos", "file_size_limit", 0),
			tell:  []dbTold{{"PATCH /v1/databases/{database_id}/storage/buckets/{bucket}", 200, photos}},
			asked: []string{"PATCH " + B + `/photos {"file_size_limit":null}`}},
		{tool: "change_bucket", args: obj("database", "shop", "bucket", "photos", "public", false, "file_size_limit", 1048576),
			tell:  []dbTold{{"PATCH /v1/databases/{database_id}/storage/buckets/{bucket}", 200, `{"name":"photos","public":false,"file_size_limit":1048576}`}},
			asked: []string{"GET /v1/databases?limit=200", "PATCH " + B + `/photos {"file_size_limit":1048576,"public":false}`}},
		{tool: "change_bucket", args: obj("database", shop, "bucket", "photos"), refused: "say what to change: public, file_size_limit, or both"},
		{tool: "change_bucket", args: obj("database", shop, "bucket", "PH", "public", true), refused: which},

		{tool: "delete_bucket", args: obj("database", shop, "bucket", "photos"),
			tell:  []dbTold{{"DELETE /v1/databases/{database_id}/storage/buckets/{bucket}", 200, photos}},
			asked: []string{"DELETE " + B + "/photos"}},
		{tool: "delete_bucket", args: obj("database", shop, "bucket", "a/b"), refused: which},

		{tool: "list_objects", args: obj("database", shop, "bucket", "photos"),
			tell:  []dbTold{{"GET /v1/databases/{database_id}/storage/buckets/{bucket}/objects", 200, files}},
			asked: []string{"GET " + B + "/photos/objects"}},
		{tool: "list_objects", args: obj("database", shop, "bucket", "photos", "after", "cats/1.png", "limit", 10),
			tell:  []dbTold{{"GET /v1/databases/{database_id}/storage/buckets/{bucket}/objects", 200, `{"object":"list","data":[],"more":false}`}},
			asked: []string{"GET " + B + "/photos/objects?after=cats%2F1.png&limit=10"}},
		{tool: "list_objects", args: obj("database", shop, "bucket", ""), refused: which},

		{tool: "delete_objects", args: obj("database", shop, "bucket", "photos", "names", []string{"cats/1.png", "<b> & é.png"}),
			tell: []dbTold{{"DELETE /v1/databases/{database_id}/storage/buckets/{bucket}/objects", 200,
				`{"snapshot":"dbs_00000000000000000000000001","deleted":["cats/1.png"],"object":"list"}`}},
			asked: []string{"DELETE " + B + `/photos/objects {"names":["cats/1.png","<b> & é.png"]}`}},
		{tool: "delete_objects", args: obj("database", shop, "bucket", "photos", "names", []string{}), refused: "names is 1 to 1000 files' names"},
		{tool: "delete_objects", args: obj("database", shop, "bucket", "photos", "names", make([]string, 1001)), refused: "names is 1 to 1000 files' names"},
		{tool: "delete_objects", args: obj("database", shop, "bucket", "x", "names", []string{"a.png"}), refused: which},

		{tool: "make_file_link", args: obj("database", shop, "bucket", "photos", "name", "cats/1.png", "for", "read"),
			tell: []dbTold{{"POST /v1/databases/{database_id}/storage/buckets/{bucket}/links", 201,
				`{"url":"https://shop.example.com/storage/v1/object/sign/photos/cats/1.png?token=made-up&x=<1>","for":"read","expires_at":"2026-12-05T10:00:00Z"}`}},
			asked: []string{"POST " + B + `/photos/links {"for":"read","name":"cats/1.png"}`}},
		{tool: "make_file_link", args: obj("database", shop, "bucket", "photos", "name", "films/big.mov", "for", "write", "seconds", 60),
			tell: []dbTold{{"POST /v1/databases/{database_id}/storage/buckets/{bucket}/links", 201,
				`{"url":"https://shop.example.com/storage/v1/object/upload/sign/photos/films/big.mov?token=made-up","for":"write","parts_url":"https://shop.example.com/storage/v1/upload/resumable","token":"made-up"}`}},
			asked: []string{"POST " + B + `/photos/links {"for":"write","name":"films/big.mov","seconds":60}`}},
		{tool: "make_file_link", args: obj("database", shop, "bucket", "photos", "name", "cats//1.png", "for", "read"), refused: whole},
		{tool: "make_file_link", args: obj("database", shop, "bucket", "photos", "name", "../keys", "for", "read"), refused: whole},
		{tool: "make_file_link", args: obj("database", shop, "bucket", "photos", "name", strings.Repeat("a", 1025), "for", "read"), refused: whole},
		{tool: "make_file_link", args: obj("database", shop, "bucket", "photos", "name", "cats/1.png", "for", "delete"), refused: "for is read or write"},

		{tool: "get_database_s3", args: obj("database", shop),
			tell: []dbTold{{"GET /v1/databases/{database_id}/storage/s3", 200,
				`{"region":"auto","endpoint":"https://shop.example.com/storage/v1/s3","path_style":true,"keys":[{"id":"made-up-key-1","created_at":"2026-12-05T09:00:00Z"}]}`}},
			asked: []string{"GET " + D + "/storage/s3"}},
		{tool: "get_database_s3", args: obj("database", " "), refused: "say which database: its id (db_...) or its name"},
	})
}

// A change of whether a bucket is public waits for its person's OK, unless their rules let agents make it alone: the answer is the
// request the API answered, with where it waits for them - and nothing approves it here: the only calls made are the change and
// who the key is.
func TestDatabaseToolsStorageHeldForItsPerson(t *testing.T) {
	f, s, shop := dbFake(t)
	request := `{"object":"request","id":"rq_00000000000000000000000002","kind":"database","state":"waiting","database":"` + shop +
		`","call":{"tool":"change_bucket"}}`
	note := "Waiting for your person's OK: nothing is done yet. Their rules for this database make agents ask first for this. Show them this " +
		"link, where request rq_00000000000000000000000002 waits for them to approve or decline it with one press: " +
		"https://app.wheelmachine.ai/wheelbase/" + shop + "/agents?account=acc_test - then wait for their answer with database_request and " +
		"wait_s, up to 600 seconds a call, again while it still waits. Once approved it is done as you asked, and they can undo it. It runs out in a day."
	runDatabaseCases(t, f, s, []dbCase{
		{tool: "change_bucket", args: obj("database", shop, "bucket", "photos", "public", true),
			tell:  []dbTold{{"PATCH /v1/databases/{database_id}/storage/buckets/{bucket}", 202, request}},
			asked: []string{"PATCH /v1/databases/" + shop + `/storage/buckets/photos {"public":true}`, "GET /v1/me"},
			want:  strings.TrimSuffix(request, "}") + `,"note":` + compact(note) + "}"},
	})
}
