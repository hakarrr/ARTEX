package sourceintel

import "testing"

// A registration that is wrapped over several lines is still a registration.
// gofmt wraps a long HandleFunc call, Flask and FastAPI decorators are
// routinely written one argument per line, Express route chains are split for
// readability, and Laravel route files do the same. Reading a file one
// physical line at a time found none of them.
func TestWrappedRouteRegistrationsAreRead(t *testing.T) {
	cases := []struct {
		name   string
		lang   string
		src    string
		method string
		path   string
		line   int
	}{
		{
			name:   "go wrapped HandleFunc",
			lang:   "go",
			src:    "package main\n\nfunc main() {\n\tmux.HandleFunc(\n\t\t\"/users/{id}\",\n\t\tgetUser,\n\t)\n}\n",
			method: "ANY",
			path:   "/users/{id}",
			line:   4,
		},
		{
			name:   "go wrapped router verb",
			lang:   "go",
			src:    "package main\n\nfunc routes(r *gin.Engine) {\n\tr.GET(\n\t\t\"/api/orders\",\n\t\tlistOrders,\n\t)\n}\n",
			method: "GET",
			path:   "/api/orders",
			line:   4,
		},
		{
			name:   "flask decorator with methods on its own line",
			lang:   "python",
			src:    "@app.route(\n    \"/admin/users\",\n    methods=[\"POST\"],\n)\ndef create_user():\n    pass\n",
			method: "POST",
			path:   "/admin/users",
			line:   1,
		},
		{
			name:   "fastapi verb decorator wrapped",
			lang:   "python",
			src:    "@app.get(\n    \"/items/{item_id}\",\n)\nasync def read_item(item_id: int):\n    pass\n",
			method: "GET",
			path:   "/items/{item_id}",
			line:   1,
		},
		{
			name:   "express route split across lines",
			lang:   "javascript",
			src:    "router.get(\n  \"/users/:id\",\n  loadUser,\n  handler\n)\n",
			method: "GET",
			path:   "/users/:id",
			line:   1,
		},
		{
			name:   "laravel route wrapped",
			lang:   "php",
			src:    "<?php\nRoute::get(\n    '/orders/{id}',\n    [OrderController::class, 'show']\n);\n",
			method: "GET",
			path:   "/orders/{id}",
			line:   2,
		},
		{
			name:   "spring mapping wrapped",
			lang:   "java",
			src:    "@RestController\npublic class C {\n    @GetMapping(\n        \"/api/v9/x\"\n    )\n    public String x() { return \"\"; }\n}\n",
			method: "GET",
			path:   "/api/v9/x",
			line:   3,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			routes, _ := scanSourceFile(tc.lang, "src/f", tc.src, DefaultMaxSnippetRunes)
			for _, r := range routes {
				if r.Method == tc.method && r.Path == tc.path {
					if r.Line != tc.line {
						t.Fatalf("route %s %s reported at line %d, want %d", r.Method, r.Path, r.Line, tc.line)
					}
					return
				}
			}
			t.Fatalf("route %s %s not found in %+v", tc.method, tc.path, routes)
		})
	}
}

// The handler is the last argument of a wrapped call, and for a framework that
// passes the action as a pair it is the action, not the bracket around it.
func TestWrappedRegistrationHandlerIsTheHandler(t *testing.T) {
	cases := []struct {
		name    string
		lang    string
		src     string
		path    string
		handler string
	}{
		{
			name:    "go wrapped handler",
			lang:    "go",
			src:     "mux.HandleFunc(\n\t\"/a\",\n\tgetA,\n)\n",
			path:    "/a",
			handler: "getA",
		},
		{
			name:    "express wrapped handler",
			lang:    "javascript",
			src:     "router.post(\n  \"/b\",\n  createB\n)\n",
			path:    "/b",
			handler: "createB",
		},
		{
			name:    "laravel controller pair",
			lang:    "php",
			src:     "<?php\nRoute::get(\n    '/c/{id}',\n    [OrderController::class, 'show']\n);\n",
			path:    "/c/{id}",
			handler: "show",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			routes, _ := scanSourceFile(tc.lang, "src/f", tc.src, DefaultMaxSnippetRunes)
			for _, r := range routes {
				if r.Path == tc.path {
					if r.Handler != tc.handler {
						t.Fatalf("handler for %s = %q, want %q", tc.path, r.Handler, tc.handler)
					}
					return
				}
			}
			t.Fatalf("route %s not found in %+v", tc.path, routes)
		})
	}
}

// Code that has been commented out is not part of the surface. A block comment
// that spans lines used to be invisible to the reader, so a registration inside
// it came back as a live route.
func TestCommentedOutCodeIsNotASurface(t *testing.T) {
	cases := []struct {
		name string
		lang string
		src  string
	}{
		{
			name: "go block comment",
			lang: "go",
			src:  "package main\n\n/*\nhttp.HandleFunc(\"/legacy\", oldHandler)\nhttp.HandleFunc(\"/older\", olderHandler)\n*/\n\nfunc main() {}\n",
		},
		{
			name: "javascript block comment",
			lang: "javascript",
			src:  "/*\nrouter.get(\"/legacy\", handler)\nrouter.post(\"/older\", handler)\n*/\nconst x = 1;\n",
		},
		{
			name: "python docstring",
			lang: "python",
			src:  "def f():\n    \"\"\"\n    @app.route(\"/ghost\", methods=[\"GET\"])\n    def ghost():\n        pass\n    \"\"\"\n    return 1\n",
		},
		{
			name: "php block comment",
			lang: "php",
			src:  "<?php\n/*\nRoute::get('/legacy', 'OldController@show');\n*/\n",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			routes, _ := scanSourceFile(tc.lang, "src/f", tc.src, DefaultMaxSnippetRunes)
			if len(routes) != 0 {
				t.Fatalf("commented-out registrations came back as routes: %+v", routes)
			}
		})
	}
}

// The same blind spot applied to sinks: a dangerous call inside a block
// comment was reported as reachable code.
func TestSinksInsideBlockCommentsAreNotReported(t *testing.T) {
	cases := []struct {
		name string
		lang string
		src  string
		kind string
	}{
		{
			name: "go exec in block comment",
			lang: "go",
			src:  "package main\n\n/*\nexec.Command(\"sh\", \"-c\", cmd)\n*/\n\nfunc main() {}\n",
			kind: SinkRCE,
		},
		{
			name: "python pickle in block comment",
			lang: "python",
			src:  "# header\n/*\nimport pickle\npickle.loads(blob)\n*/\nx = 1\n",
			kind: SinkDeserialization,
		},
		{
			name: "js exec in block comment",
			lang: "javascript",
			src:  "/*\nchild_process.exec(cmd)\n*/\nconst y = 2;\n",
			kind: SinkRCE,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, sinks := scanSourceFile(tc.lang, "src/f", tc.src, DefaultMaxSnippetRunes)
			for _, s := range sinks {
				if s.Kind == tc.kind {
					t.Fatalf("sink %s reported from commented-out code: %+v", tc.kind, s)
				}
			}
		})
	}
}

// A trailing comment is not code either: a wrapped call whose remaining lines
// are commented out must not drag the comment text into the route.
func TestTrailingCommentDoesNotJoinTheStatement(t *testing.T) {
	src := "router.get(\n  \"/api/ok\",\n  handler\n)\n// router.get(\"/api/ghost\", ghostHandler)\n"
	routes, _ := scanSourceFile("javascript", "src/f", src, DefaultMaxSnippetRunes)
	for _, r := range routes {
		if r.Path == "/api/ghost" {
			t.Fatalf("a single-line comment produced a route: %+v", r)
		}
	}
	if len(routes) != 1 {
		t.Fatalf("got %d routes, want 1: %+v", len(routes), routes)
	}
}

// A Go raw string can hold anything, including the characters that start a
// block comment. Carrying string state across lines must not turn the rest of
// the file into one long comment.
func TestGoRawStringDoesNotOpenAComment(t *testing.T) {
	src := "package main\n\nconst css = `\n/* section\n`\n\nfunc main() {\n\tmux.HandleFunc(\"/after\", afterHandler)\n}\n"
	routes, _ := scanSourceFile("go", "src/f", src, DefaultMaxSnippetRunes)
	for _, r := range routes {
		if r.Path == "/after" {
			return
		}
	}
	t.Fatalf("route after a raw string was lost: %+v", routes)
}

// A JavaScript template literal does the same thing, and it is where a CSS or
// HTML block comment realistically appears in a source tree.
func TestJSTemplateLiteralDoesNotOpenAComment(t *testing.T) {
	src := "const page = `\n/* header\n`;\nrouter.get(\"/after\", afterHandler);\n"
	routes, _ := scanSourceFile("javascript", "src/f", src, DefaultMaxSnippetRunes)
	for _, r := range routes {
		if r.Path == "/after" {
			return
		}
	}
	t.Fatalf("route after a template literal was lost: %+v", routes)
}
