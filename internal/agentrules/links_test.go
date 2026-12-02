package agentrules

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestMarkdownLinksAndAnchors(t *testing.T) {
	root := testRoot(t)
	writeFile(t, root, "docs/界面 (指南).md", "# 页面 `Grid` 布局\n\n## 重复\n\n## 重复\n\n<a name=\"custom-id\"></a>\n")
	writeFile(t, root, "docs/index.md", "# 当前章节\n")
	writeFile(t, root, "docs/example(2).md", "# Example\n")
	d := newDocuments(root)
	valid := "# 当前章节\n\n" +
		"[本节](#当前章节) [UTF-8](<界面 (指南).md#页面-grid-布局>) [引用][guide] [HTML](<界面 (指南).md#custom-id>)\n\n" +
		"[guide]: </docs/界面 (指南).md#重复-1>\n\n[转义](example\\(2\\).md#example)\n\n" +
		"`[example](missing-inline.md)`\n\n```md\n[example](missing-fenced.md)\n```\n"
	if err := d.checkLinks("docs/index.md", []byte(valid)); err != nil {
		t.Fatal(err)
	}
	invalid := "[锚点](<界面 (指南).md#无此章节>) [缺文件][missing] [空格](<missing file.md>) ![图](missing-image.png) [逃逸](../../outside.md) [本节](#找不到)\n\n" +
		"[missing]: nonexistent.md\n"
	expectError(t, d.checkLinks("docs/index.md", []byte(invalid)), "无此章节", "nonexistent.md", "missing file.md", "missing-image.png", "../../outside.md", "找不到")
}

func TestLinksRejectSymlinkOutsideRepository(t *testing.T) {
	root, outside := testRoot(t), testRoot(t)
	writeFile(t, outside, "outside.md", "Outside the checkout.\n")
	if err := os.Symlink(filepath.Join(outside, "outside.md"), filepath.Join(root, "link.md")); err != nil {
		if runtime.GOOS == "windows" || os.IsPermission(err) {
			t.Skipf("creating symlinks is unavailable: %v", err)
		}
		t.Fatal(err)
	}
	expectError(t, newDocuments(root).checkLinks("AGENTS.md", []byte("[external path](link.md)\n")), "path escapes repository")
}
