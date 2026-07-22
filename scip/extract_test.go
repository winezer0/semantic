package scip

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestExtractSymbolName(t *testing.T) {
	t.Parallel()
	tests := []struct {
		symbol string
		want   string
		lang   string // For identification only.
	}{
		// Go — scip-go 格式
		{lang: "Go", symbol: "scip-go gomod github.com/foo/bar v1.0.0 pkg.Foo().", want: "Foo"},
		{lang: "Go", symbol: "scip-go gomod github.com/foo/bar v1.0.0 internal/graph/Graph.AddNode().", want: "AddNode"},
		{lang: "Go", symbol: "scip-go gomod github.com/foo/bar v1.0.0 internal/graph/Node#Kind.", want: "Kind"},
		{lang: "Go", symbol: "scip-go gomod example.com v0.0.0 main.FuncB.func1().", want: "func1"},

		// TypeScript — scip-typescript 格式（npm 作用域包）
		{lang: "TypeScript", symbol: "scip-typescript npm @angular/core 18.0.0 Component/ngOnInit().", want: "ngOnInit"},
		{lang: "TypeScript", symbol: "scip-typescript npm lodash 4.17.0 _.debounce().", want: "debounce"},
		{lang: "TypeScript", symbol: "scip-typescript npm react 18.0.0 React.Component.setState().", want: "setState"},
		{lang: "TypeScript", symbol: "scip-typescript npm typescript 5.0.0 ts.TypeChecker#getProperties.", want: "getProperties"},

		// Java — scip-java 格式（Maven 坐标）
		{lang: "Java", symbol: "scip-java maven com.google.guava/guava 31.0.0 com.google.common.collect.ImmutableList.of().", want: "of"},
		{lang: "Java", symbol: "scip-java maven org.springframework/spring-core 6.0.0 org.springframework.web.HttpRequestHandler#handleRequest.", want: "handleRequest"},
		{lang: "Java", symbol: "scip-java maven org.apache.commons/commons-lang3 3.12.0 org.apache.commons.lang3.StringUtils.isBlank().", want: "isBlank"},

		// Python — scip-python 格式（PyPI）
		{lang: "Python", symbol: "scip-python pypi numpy 1.24.0 numpy.ndarray.reshape().", want: "reshape"},
		{lang: "Python", symbol: "scip-python pypi flask 2.3.0 flask.Flask.route().", want: "route"},
		{lang: "Python", symbol: "scip-python pypi requests 2.31.0 requests.Session.send().", want: "send"},

		// C# / .NET — scip-dotnet 格式（NuGet）
		{lang: "C#", symbol: "scip-dotnet nuget Newtonsoft.Json 13.0.0 Newtonsoft.Json.JsonConvert.SerializeObject().", want: "SerializeObject"},
		{lang: "C#", symbol: "scip-dotnet nuget System.Text.Json 8.0.0 System.Text.Json.JsonSerializer.Deserialize().", want: "Deserialize"},

		// Rust — scip-rust 格式（crates.io）
		{lang: "Rust", symbol: "scip-rust crate serde 1.0.0 serde.Serialize.serialize().", want: "serialize"},
		{lang: "Rust", symbol: "scip-rust crate tokio 1.30.0 tokio::runtime::Runtime.block_on().", want: "block_on"},

		// 空/边界
		{lang: "empty", symbol: "", want: ""},
		{lang: "whitespace", symbol: "   ", want: ""},
	}

	for _, tt := range tests {
		got := extractSymbolName(tt.symbol)
		assert.Equal(t, tt.want, got, "[%s] extractSymbolName(%q)", tt.lang, tt.symbol)
	}
}

func TestExtractTypeFromDocs(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		docs []string
		want string
	}{
		// Go — func 类型声明
		{
			name: "Go func declaration",
			docs: []string{"func Foo(w http.ResponseWriter, r *http.Request) error"},
			want: "func Foo(w http.ResponseWriter, r *http.Request) error",
		},
		{
			name: "Go type declaration",
			docs: []string{"type HandlerFunc func(ResponseWriter, *Request)"},
			want: "type HandlerFunc func(ResponseWriter, *Request)",
		},
		{
			name: "Go var declaration",
			docs: []string{"var DefaultClient *Client"},
			want: "var DefaultClient *Client",
		},
		{
			name: "Go const declaration",
			docs: []string{"const MaxInt64 = 9223372036854775807"},
			want: "const MaxInt64 = 9223372036854775807",
		},

		// TypeScript
		{
			name: "TypeScript function",
			docs: []string{"function debounce<T extends (...args: any[]) => any>(func: T, wait: number): T"},
			want: "function debounce<T extends (...args: any[]) => any>(func: T, wait: number): T",
		},
		{
			name: "TypeScript arrow function (const)",
			docs: []string{"const setState: (state: State) => void"},
			want: "const setState: (state: State) => void",
		},

		// Java
		{
			name: "Java method",
			docs: []string{"public static <T> ImmutableList<T> of(T... elements)"},
			want: "public static <T> ImmutableList<T> of(T... elements)",
		},

		// Python
		{
			name: "Python function",
			docs: []string{"def reshape(self, shape: tuple[int, ...], order: str = 'C') -> np.ndarray"},
			want: "def reshape(self, shape: tuple[int, ...], order: str = 'C') -> np.ndarray",
		},
		{
			name: "Python class",
			docs: []string{"class Flask(object):"},
			want: "class Flask(object):",
		},

		// C#
		{
			name: "C# method",
			docs: []string{"public static string SerializeObject(object value, Formatting formatting)"},
			want: "public static string SerializeObject(object value, Formatting formatting)",
		},

		// Single-line simple types (fallback matching).
		{
			name: "simple type - string",
			docs: []string{"string"},
			want: "string",
		},
		{
			name: "simple type - pointer",
			docs: []string{"*http.Client"},
			want: "*http.Client",
		},
		{
			name: "simple type without spaces",
			docs: []string{"map[string]interface{}"},
			want: "map[string]interface{}", // No spaces, hits fallback matching rule.
		},

		// Multi-line docs — take the first line.
		{
			name: "multi-line doc, first line matched",
			docs: []string{"func Foo() error\n// Foo does something\n// Deprecated: use Bar instead"},
			want: "func Foo() error",
		},
		{
			name: "multi-line doc, first line unmatched",
			docs: []string{"DoSomething does something useful\n// It handles edge cases"},
			want: "", // First line is not func/type/var/const.
		},

		// Empty/edge cases.
		{
			name: "empty docs",
			docs: []string{},
			want: "",
		},
		{
			name: "nil docs",
			docs: nil,
			want: "",
		},
		{
			name: "empty string in doc",
			docs: []string{""},
			want: "",
		},
	}

	for _, tt := range tests {
		got := extractTypeFromDocs(tt.docs)
		assert.Equal(t, tt.want, got, "TestExtractTypeFromDocs[%s]", tt.name)
	}
}
