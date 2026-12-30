package daemon

import (
	"context"
	"fmt"
	"go/ast"
	"go/format"
	"go/parser"
	"go/token"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/edynasty/codebridge/internal/projectops"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type quickOutlineInput struct {
	ProjectID string   `json:"project_id,omitempty" jsonschema:"Active Project ID from project_list. Identifies the target project workspace and resolves relative paths against the project root."`
	Cwd       string   `json:"cwd,omitempty" jsonschema:"Optional base directory (relative subdirectory inside project_id, or absolute directory path)."`
	Paths     []string `json:"paths" jsonschema:"1..40 file paths relative to project_id/cwd or absolute paths."`
	Mode      string   `json:"mode,omitempty" jsonschema:"Output mode: 'outline' (default) or 'skeleton' (body-stripped signatures)."`
	MaxBytes  int      `json:"max_bytes,omitempty" jsonschema:"Shared output byte budget across all files (default 24576, max 65536)."`
}

type outlineSymbol struct {
	Line      int    `json:"line"`
	EndLine   int    `json:"end_line,omitempty"`
	Kind      string `json:"kind"`
	Name      string `json:"name"`
	Signature string `json:"signature,omitempty"`
}

type quickOutlineFileResult struct {
	Path       string          `json:"path"`
	Language   string          `json:"language,omitempty"`
	TotalLines int             `json:"total_lines,omitempty"`
	Symbols    []outlineSymbol `json:"symbols,omitempty"`
	Text       string          `json:"text,omitempty"`
	Truncated  bool            `json:"truncated,omitempty"`
	Error      string          `json:"error,omitempty"`
}

type quickOutlineOutput struct {
	Mode      string                   `json:"mode"`
	Files     []quickOutlineFileResult `json:"files"`
	Truncated bool                     `json:"truncated"`
}

func (d *Daemon) callQuickOutline(ctx context.Context, class CallerClass, in quickOutlineInput) *mcp.CallToolResult {
	if len(in.Paths) == 0 || len(in.Paths) > fastMaxOutlinePaths {
		return fastErrorResult("invalid_input", fmt.Sprintf("paths must contain 1..%d entries", fastMaxOutlinePaths))
	}
	mode := strings.ToLower(strings.TrimSpace(in.Mode))
	if mode == "" {
		mode = "outline"
	}
	if mode != "outline" && mode != "skeleton" {
		return fastErrorResult("invalid_input", "mode must be 'outline' or 'skeleton'")
	}
	budget := clampFastBudget(in.MaxBytes, fastDefaultOutlineMaxBytes)
	targetLabel := fastBatchTargetLabel("quick_outline", fmt.Sprintf("%d files", len(in.Paths)), in.ProjectID, in.Cwd)

	return d.withNativeFileBatchGate(ctx, class, "quick_outline", targetLabel, func(grant *NativeFileGrant) (*mcp.CallToolResult, string, bool, bool) {
		base, baseErr := d.resolveFastProjectBase(grant, in.ProjectID, in.Cwd, []string{"read"})
		if baseErr != nil {
			return fastErrorResult(baseErr.category, baseErr.reason), "", false, true
		}
		files := projectops.NewScopedNativeFiles(func(canonicalPath string) bool {
			return nativeFileGrantPermits(grant, "read", canonicalPath) && base.containsCanonical(canonicalPath)
		})

		outFiles := make([]quickOutlineFileResult, 0, len(in.Paths))
		var textOut strings.Builder
		remaining := budget
		anyTrunc := false
		okCount := 0

		for idx, rawPath := range in.Paths {
			resolved, err := base.resolvePath(rawPath)
			display := d.redactFast(rawPath)
			if err != nil {
				outFiles = append(outFiles, quickOutlineFileResult{Path: display, Error: err.Error()})
				fmt.Fprintf(&textOut, "## Outline: %s\nERROR: %s\n\n", display, err.Error())
				continue
			}
			shownPath := d.redactFast(base.displayPath(resolved))
			if remaining <= 128 {
				anyTrunc = true
				outFiles = append(outFiles, quickOutlineFileResult{Path: shownPath, Truncated: true, Error: "budget_exhausted"})
				fmt.Fprintf(&textOut, "## Outline: %s\n[omitted: max_bytes budget reached; remaining %d files]\n\n", shownPath, len(in.Paths)-idx)
				break
			}

			content, _, err := d.readFullNativeFileMasked(ctx, files, resolved)
			if err != nil {
				fe := nativeFileFailure(err)
				errStr := fe.Category + ": " + fe.Reason
				outFiles = append(outFiles, quickOutlineFileResult{Path: shownPath, Error: errStr})
				fmt.Fprintf(&textOut, "## Outline: %s\nERROR: %s\n\n", shownPath, errStr)
				continue
			}

			lang, symbols, rendered := buildFileOutline(shownPath, content, mode)
			rendered = d.redactFast(rendered)
			for i := range symbols {
				symbols[i].Name = d.redactFast(symbols[i].Name)
				symbols[i].Signature = d.redactFast(symbols[i].Signature)
			}

			fileBudget := remaining - 80
			if fileBudget < 256 {
				fileBudget = 256
			}
			fileTrunc := false
			if len(rendered) > fileBudget {
				rendered, fileTrunc = truncateFastUTF8(rendered, fileBudget)
				rendered += "\n... [outline truncated]"
				anyTrunc = true
			}
			remaining -= len(rendered) + 64
			if remaining < 0 {
				remaining = 0
			}

			totalLines := len(splitLinesPreserveEmpty(content))
			outFiles = append(outFiles, quickOutlineFileResult{
				Path:       shownPath,
				Language:   lang,
				TotalLines: totalLines,
				Symbols:    symbols,
				Text:       rendered,
				Truncated:  fileTrunc,
			})
			okCount++

			headerKind := "Outline"
			if mode == "skeleton" {
				headerKind = "Skeleton"
			}
			fmt.Fprintf(&textOut, "## %s: %s (%s, %d lines)\n", headerKind, shownPath, lang, totalLines)
			if rendered == "" {
				textOut.WriteString("(no top-level symbols detected)\n\n")
			} else {
				textOut.WriteString(rendered)
				textOut.WriteString("\n\n")
			}
		}

		allFailed := okCount == 0 && len(outFiles) > 0
		out := quickOutlineOutput{Mode: mode, Files: outFiles, Truncated: anyTrunc}
		return fastToolResult(strings.TrimSpace(textOut.String()), out, allFailed), "", false, allFailed
	})
}

func buildFileOutline(path, content, mode string) (lang string, symbols []outlineSymbol, rendered string) {
	ext := strings.ToLower(filepath.Ext(path))
	lines := splitLinesPreserveEmpty(content)
	switch ext {
	case ".go":
		lang = "go"
		symbols, rendered = outlineGo(path, content, mode)
	case ".swift":
		lang = "swift"
		symbols = outlineBraceLang(lines, swiftSymbolPatterns)
		rendered = renderOutlineSymbols(symbols, mode)
	case ".ts", ".tsx", ".js", ".jsx", ".mjs", ".cjs":
		lang = "ts/js"
		symbols = outlineBraceLang(lines, tsSymbolPatterns)
		rendered = renderOutlineSymbols(symbols, mode)
	case ".py":
		lang = "python"
		symbols = outlinePython(lines)
		rendered = renderOutlineSymbols(symbols, mode)
	case ".rs":
		lang = "rust"
		symbols = outlineBraceLang(lines, rustSymbolPatterns)
		rendered = renderOutlineSymbols(symbols, mode)
	case ".java", ".kt", ".kts", ".c", ".h", ".cc", ".cpp", ".hpp", ".cs":
		lang = strings.TrimPrefix(ext, ".")
		symbols = outlineBraceLang(lines, cLikeSymbolPatterns)
		rendered = renderOutlineSymbols(symbols, mode)
	case ".md", ".mdx":
		lang = "markdown"
		symbols = outlineMarkdown(lines)
		rendered = renderOutlineSymbols(symbols, mode)
	case ".json":
		lang = "json"
		symbols = outlineJSONKeys(lines)
		rendered = renderOutlineSymbols(symbols, mode)
	case ".yaml", ".yml", ".toml":
		lang = strings.TrimPrefix(ext, ".")
		symbols = outlineYAMLKeys(lines)
		rendered = renderOutlineSymbols(symbols, mode)
	case ".sql":
		lang = "sql"
		symbols = outlineRegexLines(lines, sqlSymbolPatterns)
		rendered = renderOutlineSymbols(symbols, mode)
	default:
		lang = strings.TrimPrefix(ext, ".")
		if lang == "" {
			lang = "text"
		}
		symbols = outlineBraceLang(lines, genericSymbolPatterns)
		rendered = renderOutlineSymbols(symbols, mode)
	}
	return lang, symbols, rendered
}

func outlineGo(path, content, mode string) ([]outlineSymbol, string) {
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, path, content, 0)
	if err != nil {
		// Fall back to regex scanner when file has syntax errors during editing.
		lines := splitLinesPreserveEmpty(content)
		syms := outlineBraceLang(lines, goFallbackPatterns)
		return syms, renderOutlineSymbols(syms, mode)
	}

	var syms []outlineSymbol
	var skel strings.Builder
	if mode == "skeleton" {
		fmt.Fprintf(&skel, "package %s\n", file.Name.Name)
	}

	for _, decl := range file.Decls {
		switch d := decl.(type) {
		case *ast.FuncDecl:
			start := fset.Position(d.Pos()).Line
			end := fset.Position(d.End()).Line
			name := d.Name.Name
			kind := "func"
			if d.Recv != nil && len(d.Recv.List) > 0 {
				kind = "method"
				name = "(" + exprToString(fset, d.Recv.List[0].Type) + ")." + name
			}
			sigNode := &ast.FuncDecl{Recv: d.Recv, Name: d.Name, Type: d.Type}
			sig := strings.TrimSpace(nodeToString(fset, sigNode))
			syms = append(syms, outlineSymbol{Line: start, EndLine: end, Kind: kind, Name: name, Signature: sig})
			if mode == "skeleton" {
				fmt.Fprintf(&skel, "L%d-L%d: %s { ... }\n", start, end, sig)
			}
		case *ast.GenDecl:
			if d.Tok == token.IMPORT {
				continue
			}
			for _, spec := range d.Specs {
				switch s := spec.(type) {
				case *ast.TypeSpec:
					start := fset.Position(s.Pos()).Line
					end := fset.Position(s.End()).Line
					kind := "type"
					switch s.Type.(type) {
					case *ast.StructType:
						kind = "struct"
					case *ast.InterfaceType:
						kind = "interface"
					}
					sig := strings.TrimSpace(nodeToString(fset, s))
					oneLineSig := compactOneLine(sig, 140)
					syms = append(syms, outlineSymbol{Line: start, EndLine: end, Kind: kind, Name: s.Name.Name, Signature: oneLineSig})
					if mode == "skeleton" {
						if len(sig) > 500 {
							sig, _ = truncateFastUTF8(sig, 500)
							sig += "\n  // ..."
						}
						fmt.Fprintf(&skel, "L%d-L%d: type %s\n", start, end, sig)
					}
				case *ast.ValueSpec:
					start := fset.Position(s.Pos()).Line
					end := fset.Position(s.End()).Line
					var names []string
					for _, n := range s.Names {
						names = append(names, n.Name)
					}
					if len(names) == 0 {
						continue
					}
					kind := strings.ToLower(d.Tok.String())
					joined := strings.Join(names, ", ")
					syms = append(syms, outlineSymbol{Line: start, EndLine: end, Kind: kind, Name: joined})
					if mode == "skeleton" {
						fmt.Fprintf(&skel, "L%d: %s %s\n", start, kind, joined)
					}
				}
			}
		}
	}

	if mode == "skeleton" {
		return syms, strings.TrimSpace(skel.String())
	}
	return syms, renderOutlineSymbols(syms, mode)
}

func nodeToString(fset *token.FileSet, node any) string {
	var b strings.Builder
	if err := format.Node(&b, fset, node); err != nil {
		return ""
	}
	return b.String()
}

func exprToString(fset *token.FileSet, expr ast.Expr) string {
	return strings.TrimSpace(nodeToString(fset, expr))
}

type symbolPattern struct {
	kind string
	re   *regexp.Regexp
}

var (
	swiftSymbolPatterns = []symbolPattern{
		{"protocol", regexp.MustCompile(`^\s*(?:public|internal|private|fileprivate|open)?\s*protocol\s+([A-Za-z_]\w*)`)},
		{"struct", regexp.MustCompile(`^\s*(?:public|internal|private|fileprivate|open|final)?\s*struct\s+([A-Za-z_]\w*)`)},
		{"class", regexp.MustCompile(`^\s*(?:public|internal|private|fileprivate|open|final|@MainActor)?\s*(?:final\s+)?class\s+([A-Za-z_]\w*)`)},
		{"actor", regexp.MustCompile(`^\s*(?:public|internal|private|fileprivate)?\s*actor\s+([A-Za-z_]\w*)`)},
		{"enum", regexp.MustCompile(`^\s*(?:public|internal|private|fileprivate|open|indirect)?\s*enum\s+([A-Za-z_]\w*)`)},
		{"extension", regexp.MustCompile(`^\s*(?:public|internal|private|fileprivate)?\s*extension\s+([A-Za-z_][\w.]*)`)},
		{"func", regexp.MustCompile(`^\s*(?:@(?:objc|MainActor|discardableResult)\s+)*(?:(?:public|internal|private|fileprivate|open|override|static|class|mutating|nonmutating|final)\s+)*func\s+([A-Za-z_]\w*)`)},
		{"init", regexp.MustCompile(`^\s*(?:(?:public|internal|private|fileprivate|open|override|convenience|required)\s+)*(init\??)\s*\(`)},
		{"typealias", regexp.MustCompile(`^\s*(?:public|internal|private|fileprivate)?\s*typealias\s+([A-Za-z_]\w*)`)},
	}

	tsSymbolPatterns = []symbolPattern{
		{"interface", regexp.MustCompile(`^\s*(?:export\s+)?(?:declare\s+)?interface\s+([A-Za-z_$][\w$]*)`)},
		{"type", regexp.MustCompile(`^\s*(?:export\s+)?(?:declare\s+)?type\s+([A-Za-z_$][\w$]*)`)},
		{"enum", regexp.MustCompile(`^\s*(?:export\s+)?(?:const\s+)?enum\s+([A-Za-z_$][\w$]*)`)},
		{"class", regexp.MustCompile(`^\s*(?:export\s+)?(?:default\s+)?(?:abstract\s+)?class\s+([A-Za-z_$][\w$]*)`)},
		{"function", regexp.MustCompile(`^\s*(?:export\s+)?(?:default\s+)?(?:async\s+)?function\*?\s+([A-Za-z_$][\w$]*)`)},
		{"const", regexp.MustCompile(`^(?:export\s+)?const\s+([A-Za-z_$][\w$]*)\s*(?::[^=]+)?=\s*(?:async\s+)?(?:\([^)]*\)|[A-Za-z_$][\w$]*)\s*=>`)},
	}

	rustSymbolPatterns = []symbolPattern{
		{"mod", regexp.MustCompile(`^\s*(?:pub(?:\([^)]*\))?\s+)?mod\s+([A-Za-z_]\w*)`)},
		{"struct", regexp.MustCompile(`^\s*(?:pub(?:\([^)]*\))?\s+)?struct\s+([A-Za-z_]\w*)`)},
		{"enum", regexp.MustCompile(`^\s*(?:pub(?:\([^)]*\))?\s+)?enum\s+([A-Za-z_]\w*)`)},
		{"trait", regexp.MustCompile(`^\s*(?:pub(?:\([^)]*\))?\s+)?(?:unsafe\s+)?trait\s+([A-Za-z_]\w*)`)},
		{"impl", regexp.MustCompile(`^\s*(?:unsafe\s+)?impl(?:<[^>]*>)?\s+([A-Za-z_][\w:<>\s]+?)(?:\s+where|\s*\{)`)},
		{"fn", regexp.MustCompile(`^\s*(?:pub(?:\([^)]*\))?\s+)?(?:async\s+)?(?:unsafe\s+)?(?:const\s+)?fn\s+([A-Za-z_]\w*)`)},
		{"type", regexp.MustCompile(`^\s*(?:pub(?:\([^)]*\))?\s+)?type\s+([A-Za-z_]\w*)`)},
	}

	cLikeSymbolPatterns = []symbolPattern{
		{"class", regexp.MustCompile(`^\s*(?:(?:public|private|protected|internal|abstract|final|static|sealed|data|open)\s+)*(?:class|interface|struct|enum|record)\s+([A-Za-z_]\w*)`)},
		{"func", regexp.MustCompile(`^\s*(?:(?:public|private|protected|internal|static|virtual|override|async|inline|extern|suspend|fun)\s+)*[A-Za-z_][\w<>,\s*&\[\]?]*\s+([A-Za-z_]\w*)\s*\([^;]*$`)},
	}

	goFallbackPatterns = []symbolPattern{
		{"type", regexp.MustCompile(`^\s*type\s+([A-Za-z_]\w*)`)},
		{"func", regexp.MustCompile(`^\s*func\s+(?:\([^)]+\)\s*)?([A-Za-z_]\w*)`)},
	}

	sqlSymbolPatterns = []symbolPattern{
		{"table", regexp.MustCompile(`(?i)^\s*CREATE\s+(?:TEMP(?:ORARY)?\s+)?TABLE\s+(?:IF\s+NOT\s+EXISTS\s+)?["` + "`" + `]?([A-Za-z_][\w.]*)`)},
		{"index", regexp.MustCompile(`(?i)^\s*CREATE\s+(?:UNIQUE\s+)?INDEX\s+(?:IF\s+NOT\s+EXISTS\s+)?["` + "`" + `]?([A-Za-z_][\w.]*)`)},
		{"view", regexp.MustCompile(`(?i)^\s*CREATE\s+(?:OR\s+REPLACE\s+)?VIEW\s+["` + "`" + `]?([A-Za-z_][\w.]*)`)},
	}

	genericSymbolPatterns = []symbolPattern{
		{"def", regexp.MustCompile(`^\s*(?:export\s+)?(?:public\s+|private\s+|async\s+)?(?:class|struct|interface|enum|function|func|def|fn)\s+([A-Za-z_]\w*)`)},
	}

	pyClassRe = regexp.MustCompile(`^(\s*)class\s+([A-Za-z_]\w*)`)
	pyDefRe   = regexp.MustCompile(`^(\s*)(?:async\s+)?def\s+([A-Za-z_]\w*)`)
	mdHeadRe  = regexp.MustCompile(`^(#{1,4})\s+(.+?)\s*#*$`)
	jsonKeyRe = regexp.MustCompile(`^\s{1,4}"([^"]+)"\s*:`)
	yamlKeyRe = regexp.MustCompile(`^([A-Za-z0-9_.\-/]+)\s*:`)
	tomlSecRe = regexp.MustCompile(`^\s*(\[\[?[^\]]+\]\]?)\s*$`)
)

func outlineBraceLang(lines []string, patterns []symbolPattern) []outlineSymbol {
	var out []outlineSymbol
	for i, raw := range lines {
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" || strings.HasPrefix(trimmed, "//") || strings.HasPrefix(trimmed, "/*") || strings.HasPrefix(trimmed, "*") {
			continue
		}
		for _, p := range patterns {
			m := p.re.FindStringSubmatch(raw)
			if len(m) < 2 {
				continue
			}
			name := strings.TrimSpace(m[1])
			// Skip control statements accidentally matched by c-like func regex.
			if p.kind == "func" && (name == "if" || name == "for" || name == "while" || name == "switch" || name == "catch" || name == "return") {
				continue
			}
			endLine := findBraceEndLine(lines, i)
			sig := strings.TrimSpace(strings.TrimSuffix(trimmed, "{"))
			if len(sig) > 140 {
				sig, _ = truncateFastUTF8(sig, 140)
				sig += "..."
			}
			out = append(out, outlineSymbol{
				Line:      i + 1,
				EndLine:   endLine,
				Kind:      p.kind,
				Name:      name,
				Signature: sig,
			})
			break
		}
	}
	return out
}

func findBraceEndLine(lines []string, startIdx int) int {
	depth := 0
	opened := false
	limit := startIdx + 2000
	if limit > len(lines) {
		limit = len(lines)
	}
	for i := startIdx; i < limit; i++ {
		line := lines[i]
		inStr := byte(0)
		escaped := false
		for j := 0; j < len(line); j++ {
			ch := line[j]
			if escaped {
				escaped = false
				continue
			}
			if inStr != 0 {
				if ch == '\\' {
					escaped = true
				} else if ch == inStr {
					inStr = 0
				}
				continue
			}
			if ch == '"' || ch == '\'' || ch == '`' {
				inStr = ch
				continue
			}
			if ch == '/' && j+1 < len(line) && line[j+1] == '/' {
				break
			}
			if ch == '{' {
				depth++
				opened = true
			} else if ch == '}' {
				depth--
				if opened && depth <= 0 {
					return i + 1
				}
			}
		}
		if !opened && i >= startIdx+4 {
			return startIdx + 1
		}
	}
	return startIdx + 1
}

func outlinePython(lines []string) []outlineSymbol {
	var out []outlineSymbol
	for i, raw := range lines {
		var kind, name, indent string
		if m := pyClassRe.FindStringSubmatch(raw); len(m) == 3 {
			indent, kind, name = m[1], "class", m[2]
		} else if m := pyDefRe.FindStringSubmatch(raw); len(m) == 3 {
			indent, kind, name = m[1], "def", m[2]
		} else {
			continue
		}
		baseIndent := len(indent)
		endLine := i + 1
		for j := i + 1; j < len(lines); j++ {
			t := strings.TrimSpace(lines[j])
			if t == "" || strings.HasPrefix(t, "#") {
				continue
			}
			curIndent := len(lines[j]) - len(strings.TrimLeft(lines[j], " \t"))
			if curIndent <= baseIndent {
				break
			}
			endLine = j + 1
		}
		sig := strings.TrimSpace(raw)
		if len(sig) > 140 {
			sig, _ = truncateFastUTF8(sig, 140)
			sig += "..."
		}
		out = append(out, outlineSymbol{Line: i + 1, EndLine: endLine, Kind: kind, Name: name, Signature: sig})
	}
	return out
}

func outlineMarkdown(lines []string) []outlineSymbol {
	var out []outlineSymbol
	inFence := false
	for i, raw := range lines {
		t := strings.TrimSpace(raw)
		if strings.HasPrefix(t, "```") || strings.HasPrefix(t, "~~~") {
			inFence = !inFence
			continue
		}
		if inFence {
			continue
		}
		if m := mdHeadRe.FindStringSubmatch(t); len(m) == 3 {
			out = append(out, outlineSymbol{
				Line: i + 1,
				Kind: fmt.Sprintf("h%d", len(m[1])),
				Name: strings.TrimSpace(m[2]),
			})
		}
	}
	return out
}

func outlineJSONKeys(lines []string) []outlineSymbol {
	var out []outlineSymbol
	for i, raw := range lines {
		if m := jsonKeyRe.FindStringSubmatch(raw); len(m) == 2 {
			out = append(out, outlineSymbol{Line: i + 1, Kind: "key", Name: m[1]})
		}
	}
	return out
}

func outlineYAMLKeys(lines []string) []outlineSymbol {
	var out []outlineSymbol
	for i, raw := range lines {
		if m := tomlSecRe.FindStringSubmatch(raw); len(m) == 2 {
			out = append(out, outlineSymbol{Line: i + 1, Kind: "section", Name: m[1]})
			continue
		}
		if strings.HasPrefix(raw, " ") || strings.HasPrefix(raw, "\t") || strings.HasPrefix(strings.TrimSpace(raw), "#") {
			continue
		}
		if m := yamlKeyRe.FindStringSubmatch(raw); len(m) == 2 {
			out = append(out, outlineSymbol{Line: i + 1, Kind: "key", Name: m[1]})
		}
	}
	return out
}

func outlineRegexLines(lines []string, patterns []symbolPattern) []outlineSymbol {
	var out []outlineSymbol
	for i, raw := range lines {
		for _, p := range patterns {
			if m := p.re.FindStringSubmatch(raw); len(m) >= 2 {
				out = append(out, outlineSymbol{Line: i + 1, Kind: p.kind, Name: m[1], Signature: strings.TrimSpace(raw)})
				break
			}
		}
	}
	return out
}

func renderOutlineSymbols(syms []outlineSymbol, mode string) string {
	if len(syms) == 0 {
		return ""
	}
	var b strings.Builder
	for _, s := range syms {
		lineTag := fmt.Sprintf("L%d", s.Line)
		if s.EndLine > s.Line {
			lineTag = fmt.Sprintf("L%d-L%d", s.Line, s.EndLine)
		}
		if mode == "skeleton" && s.Signature != "" {
			fmt.Fprintf(&b, "%s [%s] %s\n", lineTag, s.Kind, s.Signature)
		} else {
			fmt.Fprintf(&b, "%s [%s] %s\n", lineTag, s.Kind, s.Name)
		}
	}
	return strings.TrimSpace(b.String())
}
