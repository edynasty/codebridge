package daemon

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/edynasty/codebridge/internal/hostipc"
	"github.com/edynasty/codebridge/internal/pluginpkg"
)

func TestNormalizeEmbeddedPublicURL(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{"", ""},
		{"   ", ""},
		{"cb.edynasty.asia", "https://cb.edynasty.asia"},
		{"cb.edynasty.asia\nhttps://cb.edynasty.asia", "https://cb.edynasty.asia"},
		{"https://cb.edynasty.asia/", "https://cb.edynasty.asia"},
		{"https://cb.edynasty.asia/mcp", "https://cb.edynasty.asia"},
		{"https://cb.edynasty.asia/sse/", "https://cb.edynasty.asia"},
		{"  https://demo.trycloudflare.com  \n  extra  ", "https://demo.trycloudflare.com"},
		{"http://127.0.0.1:8090/mcp", "http://127.0.0.1:8090"},
	}
	for _, tc := range cases {
		if got := normalizeEmbeddedPublicURL(tc.in); got != tc.want {
			t.Errorf("normalizeEmbeddedPublicURL(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestHostIPCHubExportPackage(t *testing.T) {
	d := startDaemon(t, nil)
	d.verifyAppPeerForTests = func(int) error { return nil }
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	// Configure embedded hub with a multiline public_url to also verify normalization.
	embStatus, err := d.ConfigureEmbeddedHubRequest(ctx, EmbeddedHubConfigureRequest{
		EmbeddedHubOverride: EmbeddedHubOverride{
			Enabled:    true,
			ListenAddr: "127.0.0.1:0",
			PublicURL:  "cb.example.test\nhttps://cb.example.test/mcp",
			AuthMode:   "bearer",
		},
	})
	if err != nil {
		t.Fatalf("ConfigureEmbeddedHubRequest: %v", err)
	}
	if embStatus.PublicURL != "https://cb.example.test" {
		t.Fatalf("normalized public_url = %q, want https://cb.example.test", embStatus.PublicURL)
	}

	app, err := hostipc.Dial(ctx, hostipc.ClientOptions{
		SocketPath:   d.Config().HostSocket,
		Role:         hostipc.RoleApp,
		Capabilities: []hostipc.Capability{hostipc.CapHost, hostipc.CapHub},
	})
	if err != nil {
		t.Fatalf("dial app: %v", err)
	}
	defer app.Close()

	outDir := t.TempDir()

	// 1. Export Gemini/Muse standalone skills.zip (auto-detects active public URL).
	skillsPath := filepath.Join(outDir, "codebridge-gemini-skills.zip")
	var skillsRes ExportPackageResult
	if herr := app.Call(ctx, hostipc.MethodHubExportPackage, ExportPackageRequest{
		Kind:       ExportKindGeminiSkills,
		OutputPath: skillsPath,
	}, &skillsRes); herr != nil {
		t.Fatalf("hub.export_package gemini_skills: %v", herr)
	}
	if skillsRes.SizeBytes <= 0 || skillsRes.FileCount < 7 || len(skillsRes.SHA256) != 64 {
		t.Fatalf("unexpected gemini_skills result: %+v", skillsRes)
	}
	if skillsRes.MCPURL != "https://cb.example.test/mcp" {
		t.Fatalf("skills MCPURL = %q, want https://cb.example.test/mcp", skillsRes.MCPURL)
	}
	zr, err := zip.OpenReader(skillsPath)
	if err != nil {
		t.Fatalf("open skills zip: %v", err)
	}
	defer zr.Close()
	hasRootSkill := false
	hasSetupRef := false
	readmeBody := ""
	for _, f := range zr.File {
		if strings.Contains(f.Name, "openai.yaml") || strings.Contains(f.Name, ".codex-plugin") || f.Name == ".app.json" {
			t.Fatalf("gemini_skills zip must not contain OpenAI-only file %q", f.Name)
		}
		if !strings.HasSuffix(f.Name, ".md") {
			t.Fatalf("gemini_skills zip must only contain .md files, found %q", f.Name)
		}
		if f.Name == "SKILL.md" {
			hasRootSkill = true
		}
		if f.Name == "references/codebridge-setup.md" {
			hasSetupRef = true
		}
		if f.Name == "README.md" {
			rc, err := f.Open()
			if err != nil {
				t.Fatalf("open README: %v", err)
			}
			b, _ := io.ReadAll(rc)
			_ = rc.Close()
			readmeBody = string(b)
		}
	}
	if !hasRootSkill {
		t.Fatal("gemini_skills zip missing top-level SKILL.md")
	}
	if !hasSetupRef {
		t.Fatal("gemini_skills zip missing references/codebridge-setup.md")
	}
	if len(skillsRes.Skills) != 7 {
		t.Fatalf("gemini_skills reported skills = %v, want 7 reference modules", skillsRes.Skills)
	}
	if !strings.Contains(readmeBody, "https://cb.example.test/mcp") {
		t.Fatalf("gemini_skills README did not embed active endpoint URL:\n%s", readmeBody)
	}

	// 1b. Export Gemini/Muse skill directly to a folder ready for Gemini Web drag-and-drop.
	skillDir := filepath.Join(outDir, "codebridge")
	var dirRes ExportPackageResult
	if herr := app.Call(ctx, hostipc.MethodHubExportPackage, ExportPackageRequest{
		Kind:       ExportKindGeminiSkillsDir,
		OutputPath: skillDir,
	}, &dirRes); herr != nil {
		t.Fatalf("hub.export_package gemini_skills_dir: %v", herr)
	}
	if dirRes.SizeBytes <= 0 || dirRes.FileCount != 9 || len(dirRes.SHA256) != 64 || len(dirRes.Skills) != 7 {
		t.Fatalf("unexpected gemini_skills_dir result: %+v", dirRes)
	}
	if rawRoot, err := os.ReadFile(filepath.Join(skillDir, "SKILL.md")); err != nil || !strings.HasPrefix(string(rawRoot), "---\nname: codebridge\n") {
		t.Fatalf("exported folder missing valid root SKILL.md: err=%v", err)
	}
	if _, err := os.Stat(filepath.Join(skillDir, "references", "codebridge-code.md")); err != nil {
		t.Fatalf("exported folder missing references/codebridge-code.md: %v", err)
	}

	// 1c. Export Gemini Chrome Guardian extension as .zip and unpacked directory.
	extZipPath := filepath.Join(outDir, "codebridge-gemini-guardian.zip")
	var extZipRes ExportPackageResult
	if herr := app.Call(ctx, hostipc.MethodHubExportPackage, ExportPackageRequest{
		Kind:       ExportKindGeminiChromeExt,
		OutputPath: extZipPath,
	}, &extZipRes); herr != nil {
		t.Fatalf("hub.export_package gemini_chrome_ext: %v", herr)
	}
	wantExtVer := pluginpkg.EmbeddedChromeExtVersion()
	if extZipRes.SizeBytes <= 0 || extZipRes.FileCount < 10 || len(extZipRes.SHA256) != 64 || extZipRes.Version != wantExtVer {
		t.Fatalf("unexpected gemini_chrome_ext result: %+v (want version %q)", extZipRes, wantExtVer)
	}
	if extZipRes.MCPURL != "" {
		t.Fatalf("gemini_chrome_ext should not report MCPURL, got %q", extZipRes.MCPURL)
	}
	ezr, err := zip.OpenReader(extZipPath)
	if err != nil {
		t.Fatalf("open chrome ext zip: %v", err)
	}
	defer ezr.Close()
	hasManifest := false
	hasGuardian := false
	for _, f := range ezr.File {
		if strings.HasPrefix(f.Name, "tests/") || strings.HasSuffix(f.Name, ".go") {
			t.Fatalf("gemini_chrome_ext zip must not contain dev file %q", f.Name)
		}
		if f.Name == "manifest.json" {
			hasManifest = true
		}
		if f.Name == "content/guardian.js" {
			hasGuardian = true
		}
	}
	if !hasManifest || !hasGuardian {
		t.Fatalf("gemini_chrome_ext zip missing core files (manifest=%v guardian=%v)", hasManifest, hasGuardian)
	}

	extDir := filepath.Join(outDir, "gemini-auto-allow")
	var extDirRes ExportPackageResult
	if herr := app.Call(ctx, hostipc.MethodHubExportPackage, ExportPackageRequest{
		Kind:       ExportKindGeminiChromeExtDir,
		OutputPath: extDir,
	}, &extDirRes); herr != nil {
		t.Fatalf("hub.export_package gemini_chrome_ext_dir: %v", herr)
	}
	if extDirRes.SizeBytes <= 0 || extDirRes.FileCount < 10 || len(extDirRes.SHA256) != 64 || extDirRes.Version != wantExtVer {
		t.Fatalf("unexpected gemini_chrome_ext_dir result: %+v (want version %q)", extDirRes, wantExtVer)
	}
	if _, err := os.Stat(filepath.Join(extDir, "manifest.json")); err != nil {
		t.Fatalf("exported extension dir missing manifest.json: %v", err)
	}
	if _, err := os.Stat(filepath.Join(extDir, "embed.go")); !os.IsNotExist(err) {
		t.Fatalf("exported extension dir must not include embed.go")
	}

	// 2. Export ChatGPT unified .tar.gz with custom plugin_asdk_app_ ID normalization.
	unifiedPath := filepath.Join(outDir, "codebridge-unified.tar.gz")
	var unifiedRes ExportPackageResult
	if herr := app.Call(ctx, hostipc.MethodHubExportPackage, ExportPackageRequest{
		Kind:       ExportKindChatGPTUnified,
		OutputPath: unifiedPath,
		AppID:      "plugin_asdk_app_demo12345",
	}, &unifiedRes); herr != nil {
		t.Fatalf("hub.export_package chatgpt_unified: %v", herr)
	}
	if unifiedRes.AppID != "asdk_app_demo12345" {
		t.Fatalf("unified AppID = %q, want asdk_app_demo12345", unifiedRes.AppID)
	}
	tf, err := os.Open(unifiedPath)
	if err != nil {
		t.Fatalf("open unified tar.gz: %v", err)
	}
	defer tf.Close()
	gr, err := gzip.NewReader(tf)
	if err != nil {
		t.Fatalf("gzip reader: %v", err)
	}
	defer gr.Close()
	tr := tar.NewReader(gr)
	seenAppJSON := false
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatalf("tar next: %v", err)
		}
		if hdr.Name == "mcp.json" || hdr.Name == ".mcp.json" {
			t.Fatalf("chatgpt_unified must not include %q", hdr.Name)
		}
		if hdr.Name == ".app.json" {
			seenAppJSON = true
			raw, _ := io.ReadAll(tr)
			if !strings.Contains(string(raw), "asdk_app_demo12345") {
				t.Fatalf(".app.json missing normalized app_id: %s", raw)
			}
		}
	}
	if !seenAppJSON {
		t.Fatal("chatgpt_unified archive missing .app.json")
	}

	// 3. Export ChatGPT/Codex full V2 .zip with explicit mcp_url + app_id.
	fullPluginPath := filepath.Join(outDir, "codebridge-plugin-v2.zip")
	var pluginRes ExportPackageResult
	if herr := app.Call(ctx, hostipc.MethodHubExportPackage, ExportPackageRequest{
		Kind:       ExportKindChatGPTFullPlugin,
		OutputPath: fullPluginPath,
		MCPURL:     "https://custom.example.com",
		AppID:      "asdk_app_custom999",
	}, &pluginRes); herr != nil {
		t.Fatalf("hub.export_package chatgpt_plugin: %v", herr)
	}
	if pluginRes.MCPURL != "https://custom.example.com/mcp" {
		t.Fatalf("plugin MCPURL = %q, want https://custom.example.com/mcp", pluginRes.MCPURL)
	}
	pzr, err := zip.OpenReader(fullPluginPath)
	if err != nil {
		t.Fatalf("open plugin zip: %v", err)
	}
	defer pzr.Close()
	foundMCP := false
	for _, f := range pzr.File {
		if f.Name == "mcp.json" {
			foundMCP = true
			rc, _ := f.Open()
			b, _ := io.ReadAll(rc)
			_ = rc.Close()
			var doc map[string]any
			if err := json.Unmarshal(b, &doc); err != nil {
				t.Fatalf("parse mcp.json: %v", err)
			}
			servers := doc["mcpServers"].(map[string]any)
			cb := servers["codebridge"].(map[string]any)
			if cb["url"] != "https://custom.example.com/mcp" {
				t.Fatalf("mcp.json url = %v, want https://custom.example.com/mcp", cb["url"])
			}
		}
	}
	if !foundMCP {
		t.Fatal("chatgpt_plugin zip missing mcp.json")
	}

	// 4. Reject relative path and non-archive extensions cleanly.
	var badRes ExportPackageResult
	if herr := app.Call(ctx, hostipc.MethodHubExportPackage, ExportPackageRequest{
		Kind:       ExportKindGeminiSkills,
		OutputPath: "relative.zip",
	}, &badRes); herr == nil {
		t.Fatal("expected relative output_path to fail")
	}
	if herr := app.Call(ctx, hostipc.MethodHubExportPackage, ExportPackageRequest{
		Kind:       ExportKindGeminiSkills,
		OutputPath: filepath.Join(outDir, "bad.txt"),
	}, &badRes); herr == nil {
		t.Fatal("expected non-archive output_path to fail")
	}
}
