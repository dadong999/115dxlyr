package main

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"testing"

	"dnflocal/internal/characters"
)

// cn115CSharpOps is the complete set of Category-1 opcodes registered by the C#
// server (K:\DNF115\115cn-public\src), extracted with Roslyn from
// ServerComposition plus every IGameMessageHandler instantiation
// (see 修复/C#-Go协议玩法缺口清单_v2.md for the method).
var cn115CSharpOps = []uint16{
	0, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 13, 14, 15, 16, 17, 18, 19, 20, 21, 22, 23, 25, 26, 27, 28, 29, 30, 31,
	32, 33, 34, 36, 37, 38, 39, 40, 41, 42, 44, 45, 46, 47, 63, 64, 80, 95, 96, 100, 102, 117, 120, 135, 143,
	160, 166, 191, 202, 205, 208, 211, 212, 215, 217, 235, 236, 240, 254, 272, 283, 295, 305, 306, 307, 308,
	331, 332, 393, 404, 405, 408, 409, 430, 451, 467, 475, 483, 490, 495, 500, 502, 507, 510, 527, 585, 593,
	649, 650, 651, 654, 656, 657, 658, 661, 680, 681, 684, 705, 706, 707, 778, 795, 806, 814, 825, 857, 862, 883,
	897, 960, 972, 1015, 1016, 1017, 1018, 1122, 1346, 1353, 1395, 1406, 1421, 1431, 1432, 1434, 1438, 1468,
	1469, 1470, 1532, 1539, 1546, 1554, 1562, 1565, 1592, 1635, 1646, 1677, 1716, 1719, 1720, 1722, 1725, 1736,
	1737, 1739, 1740, 1774, 1784, 1785, 1787, 1811, 1823, 1824, 1852, 1853, 1854, 1876, 1892, 1899, 1901, 1902,
	1905, 1908, 1910, 1911, 1912, 1913, 1914, 1915, 1916, 1917, 1922, 1924, 1925, 1926, 1927, 1928, 1962, 1983, 1984, 1987, 1991, 1992, 2008, 2009, 2010, 2013, 2014, 2023, 2040, 2043,
	2044, 2045, 2046, 2047, 2059, 2062, 2065, 2069, 2070, 2072, 2074, 2075, 2079, 2080, 2084, 2089, 2116, 2130,
	2131, 2132, 2133, 2135, 2136, 2137, 2139, 2143, 2145, 2146, 2147, 2173, 2177, 2178, 2179, 2188, 2192, 2193,
	2194, 2200, 2201, 2227, 2251, 2255, 2257, 2258, 2259, 2260, 2266, 2268, 2269, 2270, 2271, 2272, 2273, 2275,
	2277, 2278, 2279, 2281, 2282, 2283, 2285, 2286, 2289, 2290, 2291, 2292, 2294, 2300, 2304, 2305, 2307, 2309,
	2315, 2316, 2334, 2345, 2346, 2347, 2348, 2350, 2351, 2352, 2353, 2355, 2356, 2363, 2364, 2368, 2372, 2377,
	2381, 2382, 2387, 2392, 2393, 2394, 2395, 2396, 2397, 2398, 2399, 2400, 2407, 2408, 2409, 2415, 2416, 2422,
	2423, 2424, 2425, 2426, 2427, 2471, 2472, 2473,
	2475, 2486, 2496,
}

// cn115IndirectOps lists opcodes the Go server routes through a variable or a
// helper that this static scan cannot follow (for example the prelogin gate id
// resolved from the client build). Keep it short and justified.
var cn115IndirectOps = []uint16{}

func TestCn115OpcodeCoverage(t *testing.T) {
	covered := map[uint16]string{}
	for _, op := range cn115NewOps {
		covered[op] = "cn115_ops.go"
	}
	for _, op := range compatRoutedOps() {
		covered[op] = "compat_ops.go"
	}
	for _, op := range cn115IndirectOps {
		covered[op] = "indirect"
	}
	// "一协议一文件"注册表(cn115_opNNN.go 的 init() 登记)。
	for op := range cn115ProtoHandlers {
		if _, ok := covered[op]; !ok {
			covered[op] = "cn115_op"
		}
	}
	for op, where := range staticRoutedOps(t) {
		if _, ok := covered[op]; !ok {
			covered[op] = where
		}
	}
	var missing []uint16
	for _, op := range cn115CSharpOps {
		if _, ok := covered[op]; !ok {
			missing = append(missing, op)
		}
	}
	if len(missing) == 0 {
		return
	}
	sort.Slice(missing, func(i, j int) bool { return missing[i] < missing[j] })
	var b strings.Builder
	for _, op := range missing {
		b.WriteString(fmt.Sprintf("%d ", op))
	}
	t.Fatalf("%d C# opcodes have no Go route: %s", len(missing), strings.TrimSpace(b.String()))
}

// compatRoutedOps returns the opcodes owned by compatOpsDispatch.
func compatRoutedOps() []uint16 {
	return []uint16{
		527, 549, 593, 651, 654, 778, 795, 806, 857, 874, 1018, 1346, 1539, 1592, 1635, 1719, 1720, 1722,
		1725, 1737, 1739, 1740, 1811, 1852, 1853, 1854, 1876, 1892, 1902, 1905, 1962, 1987, 1991, 1992, 2008,
		2009, 2013, 2014, 2065, 2069, 2070, 2072, 2074, 2075, 2084, 2116, 2130, 2131, 2132, 2133, 2136, 2137,
		2145, 2146, 2147, 2173, 2188, 2192, 2193, 2200, 2201, 2257, 2258, 2259, 2282, 2283, 2285, 2300, 2304,
		2305, 2307, 2309, 2334, 2345, 2346, 2350, 2351, 2352, 2353, 2363, 2364, 2368, 2381, 2387, 2408, 2409,
		2415, 2425, 2426, 2427, 2471, 2472, 2473, 2486,
	}
}

// staticRoutedOps scans the package for opcodes compared against frame.ID or a
// parameter that receives frame.ID, resolving named constants across the module.
func staticRoutedOps(t *testing.T) map[uint16]string {
	t.Helper()
	moduleRoot, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	fset := token.NewFileSet()
	consts := map[string]int{}
	walk := func(dir string, fn func(path string, f *ast.File)) {
		_ = filepath.Walk(dir, func(path string, info os.FileInfo, err error) error {
			if err != nil || info.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return nil
			}
			f, perr := parser.ParseFile(fset, path, nil, 0)
			if perr != nil {
				return nil
			}
			fn(path, f)
			return nil
		})
	}
	walk(moduleRoot, func(path string, f *ast.File) {
		for _, d := range f.Decls {
			gd, ok := d.(*ast.GenDecl)
			if !ok || (gd.Tok != token.CONST && gd.Tok != token.VAR) {
				continue
			}
			for _, sp := range gd.Specs {
				vs, ok := sp.(*ast.ValueSpec)
				if !ok || len(vs.Values) == 0 {
					continue
				}
				for i, name := range vs.Names {
					if i >= len(vs.Values) {
						break
					}
					if v, ok := intValue(vs.Values[i], consts); ok {
						consts[name.Name] = v
						consts[f.Name.Name+"."+name.Name] = v
					}
				}
			}
		}
	})

	funcs := map[string][]*ast.FuncDecl{}
	var files []*ast.File
	var paths []string
	// Collect declarations from the whole module, not just this package: several
	// opcodes are routed by a handler in internal/quest, internal/characters or
	// internal/tutorial that receives frame.ID as a parameter.
	walk(moduleRoot, func(path string, f *ast.File) {
		files = append(files, f)
		paths = append(paths, path)
		for _, d := range f.Decls {
			if fd, ok := d.(*ast.FuncDecl); ok {
				funcs[fd.Name.Name] = append(funcs[fd.Name.Name], fd)
			}
		}
	})

	params := map[string]map[string]bool{}
	mark := func(callee string, idx int) {
		target := callee
		if strings.Contains(callee, ".") {
			parts := strings.Split(callee, ".")
			target = parts[len(parts)-1]
		}
		for _, fd := range funcs[target] {
			names := paramNames(fd)
			if idx < len(names) {
				if params[target] == nil {
					params[target] = map[string]bool{}
				}
				params[target][names[idx]] = true
			}
		}
	}
	isFrameID := func(e ast.Expr) bool {
		sel, ok := e.(*ast.SelectorExpr)
		if !ok {
			return false
		}
		id, ok := sel.X.(*ast.Ident)
		return ok && id.Name == "frame" && sel.Sel.Name == "ID"
	}
	for i, f := range files {
		_ = paths[i]
		ast.Inspect(f, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			name := calleeName(call)
			for idx, a := range call.Args {
				if isFrameID(a) {
					mark(name, idx)
				}
			}
			return true
		})
	}
	for iter := 0; iter < 8; iter++ {
		for fn, ps := range params {
			for _, fd := range funcs[fn] {
				ast.Inspect(fd, func(n ast.Node) bool {
					call, ok := n.(*ast.CallExpr)
					if !ok {
						return true
					}
					name := calleeName(call)
					for idx, a := range call.Args {
						if id, ok := a.(*ast.Ident); ok && ps[id.Name] {
							mark(name, idx)
						}
					}
					return true
				})
			}
		}
	}

	out := map[uint16]string{}
	// Range gates are only recognised in the exact `id >= A && id <= B` form.
	// Pairing loose bounds across a whole function would over-report coverage.
	for _, f := range files {
		var decls []*ast.FuncDecl
		for _, d := range f.Decls {
			if fd, ok := d.(*ast.FuncDecl); ok {
				decls = append(decls, fd)
			}
		}
		enclosing := func(pos token.Pos) string {
			name := ""
			for _, fd := range decls {
				if fd.Pos() <= pos && pos <= fd.End() {
					name = fd.Name.Name
				}
			}
			return name
		}
		tracked := func(e ast.Expr, pos token.Pos) bool {
			if isFrameID(e) {
				return true
			}
			if id, ok := e.(*ast.Ident); ok {
				fn := enclosing(pos)
				return params[fn] != nil && params[fn][id.Name]
			}
			return false
		}
		// boundOf reports the constant a tracked id is compared against and
		// whether that comparison is an upper bound.
		boundOf := func(e ast.Expr, pos token.Pos) (int, bool, bool) {
			be, ok := e.(*ast.BinaryExpr)
			if !ok {
				return 0, false, false
			}
			var bound int
			var ok2 bool
			upper := be.Op == token.LEQ || be.Op == token.LSS
			switch be.Op {
			case token.GEQ, token.GTR, token.LEQ, token.LSS:
			default:
				return 0, false, false
			}
			if tracked(be.X, pos) {
				bound, ok2 = intValue(be.Y, consts)
			} else if tracked(be.Y, pos) {
				bound, ok2 = intValue(be.X, consts)
				upper = !upper
			}
			if !ok2 || bound < 0 || bound > 0xffff {
				return 0, false, false
			}
			return bound, upper, true
		}
		ast.Inspect(f, func(n ast.Node) bool {
			switch v := n.(type) {
			case *ast.SwitchStmt:
				if v.Tag == nil || !tracked(v.Tag, v.Pos()) {
					return true
				}
				for _, b := range v.Body.List {
					cc, ok := b.(*ast.CaseClause)
					if !ok {
						continue
					}
					for _, e := range cc.List {
						if op, ok := intValue(e, consts); ok && op >= 0 && op <= 0xffff {
							out[uint16(op)] = "switch"
						}
					}
				}
			case *ast.BinaryExpr:
				if v.Op == token.LAND {
					a, aUpper, aOK := boundOf(v.X, v.Pos())
					b, bUpper, bOK := boundOf(v.Y, v.Pos())
					if aOK && bOK && aUpper != bUpper {
						lo, hi := a, b
						if aUpper {
							lo, hi = b, a
						}
						if lo <= hi {
							for op := lo; op <= hi; op++ {
								out[uint16(op)] = "range:" + enclosing(v.Pos())
							}
						}
					}
					return true
				}
				if v.Op != token.EQL && v.Op != token.NEQ {
					return true
				}
				if !tracked(v.X, v.Pos()) && !tracked(v.Y, v.Pos()) {
					return true
				}
				for _, side := range []ast.Expr{v.X, v.Y} {
					if op, ok := intValue(side, consts); ok && op >= 0 && op <= 0xffff {
						out[uint16(op)] = "compare"
					}
				}
			}
			return true
		})
	}
	return out
}

func calleeName(call *ast.CallExpr) string {
	switch fn := call.Fun.(type) {
	case *ast.Ident:
		return fn.Name
	case *ast.SelectorExpr:
		return fn.Sel.Name
	}
	return ""
}

func paramNames(fd *ast.FuncDecl) []string {
	var out []string
	if fd.Type.Params == nil {
		return out
	}
	for _, f := range fd.Type.Params.List {
		if len(f.Names) == 0 {
			out = append(out, "_")
			continue
		}
		for _, nm := range f.Names {
			out = append(out, nm.Name)
		}
	}
	return out
}

func intValue(e ast.Expr, consts map[string]int) (int, bool) {
	switch v := e.(type) {
	case *ast.BasicLit:
		if v.Kind == token.INT {
			n, err := strconv.Atoi(v.Value)
			if err == nil {
				return n, true
			}
		}
	case *ast.ParenExpr:
		return intValue(v.X, consts)
	case *ast.UnaryExpr:
		if v.Op == token.SUB {
			if n, ok := intValue(v.X, consts); ok {
				return -n, true
			}
		}
	case *ast.CallExpr:
		if len(v.Args) == 1 {
			return intValue(v.Args[0], consts)
		}
	case *ast.Ident:
		if n, ok := consts[v.Name]; ok {
			return n, true
		}
	case *ast.SelectorExpr:
		if id, ok := v.X.(*ast.Ident); ok {
			if n, ok := consts[id.Name+"."+v.Sel.Name]; ok {
				return n, true
			}
		}
		if n, ok := consts[v.Sel.Name]; ok {
			return n, true
		}
	}
	return 0, false
}

// TestCn115NewOpsDispatch verifies every opcode claimed by cn115_ops.go is
// actually routed and never errors on a minimal environment.
func TestCn115NewOpsDispatch(t *testing.T) {
	for _, op := range cn115NewOps {
		var sent []uint16
		env := compatOpEnv{
			op:    op,
			plain: nil,
			raw:   nil,
			send: func(kind byte, id uint16, payload []byte) error {
				sent = append(sent, id)
				return nil
			},
			event: func(map[string]any) {},
		}
		handled, err := cn115OpsDispatch(env)
		if !handled {
			t.Errorf("opcode %d not handled by cn115 layer", op)
		}
		if err != nil {
			t.Errorf("opcode %d returned error: %v", op, err)
		}
	}
}

// TestCn115PlatformHandshakeReply pins the C2496 acknowledgement shape.
func TestCn115PlatformHandshakeReply(t *testing.T) {
	var body []byte
	env := compatOpEnv{
		op:  2496,
		raw: make([]byte, 13+16),
		send: func(kind byte, id uint16, payload []byte) error {
			if kind != 1 || id != 2496 {
				t.Fatalf("unexpected frame kind=%d id=%d", kind, id)
			}
			body = payload
			return nil
		},
		event: func(map[string]any) {},
	}
	if handled, err := cn115OpsDispatch(env); !handled || err != nil {
		t.Fatalf("handled=%v err=%v", handled, err)
	}
	if len(body) != 9 || body[0] != 1 {
		t.Fatalf("unexpected handshake body %x", body)
	}
	if got := uint64(body[1]) | uint64(body[2])<<8; got != cn115PlatformAckValue {
		t.Fatalf("ack value %d want %d", got, cn115PlatformAckValue)
	}
}

// TestCn115SortLockRejectsUnknownAddress pins the C705/C706 failure body.
func TestCn115SortLockRejectsUnknownAddress(t *testing.T) {
	store, err := characters.Open(filepath.Join(t.TempDir(), "sortlock.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	role := &characters.Role{ID: 4242}
	var body []byte
	env := compatOpEnv{
		store: store,
		role:  role,
		op:    705,
		raw:   make([]byte, 21),
		plain: []byte{3, 0, 0, 0, 0, 0, 0, 0},
		send: func(kind byte, id uint16, payload []byte) error {
			body = payload
			return nil
		},
		event: func(map[string]any) {},
	}
	if handled, err := cn115OpsDispatch(env); !handled || err != nil {
		t.Fatalf("handled=%v err=%v", handled, err)
	}
	if len(body) != 8 || body[0] != 0 {
		t.Fatalf("unexpected failure body %x", body)
	}
	if code := uint16(body[1]) | uint16(body[2])<<8; code != 19 {
		t.Fatalf("failure code %d want 19", code)
	}
	if body[3] != 3 {
		t.Fatalf("space echo %d want 3", body[3])
	}
}
