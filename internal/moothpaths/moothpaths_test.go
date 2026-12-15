package moothpaths

import (
	"os"
	"path/filepath"
	"testing"
)

// writeRepoFile 在临时仓根写一个文件（自动建父目录）。
func writeRepoFile(t *testing.T, root, rel, content string) {
	t.Helper()
	path := filepath.Join(root, rel)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("建父目录 %s: %v", filepath.Dir(path), err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("写文件 %s: %v", path, err)
	}
}

// mustNotExist 断言路径不存在。
func mustNotExist(t *testing.T, path string) {
	t.Helper()
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("路径应不存在: %s（err=%v）", path, err)
	}
}

func TestResolveMatrix(t *testing.T) {
	const newContent = "from-new"
	const legacyContent = "from-legacy"

	cases := []struct {
		name      string
		setup     func(t *testing.T, root string)
		wantRel   string
		wantFound bool
	}{
		{
			name:      "仅新取新",
			setup:     func(t *testing.T, root string) { writeRepoFile(t, root, OriginFile, newContent) },
			wantRel:   OriginFile,
			wantFound: true,
		},
		{
			name:      "仅旧取旧",
			setup:     func(t *testing.T, root string) { writeRepoFile(t, root, LegacyOriginFile, legacyContent) },
			wantRel:   LegacyOriginFile,
			wantFound: true,
		},
		{
			name: "双存取新",
			setup: func(t *testing.T, root string) {
				writeRepoFile(t, root, OriginFile, newContent)
				writeRepoFile(t, root, LegacyOriginFile, legacyContent)
			},
			wantRel:   OriginFile,
			wantFound: true,
		},
		{
			name:      "均无返回新路径与未找到",
			setup:     func(t *testing.T, root string) {},
			wantRel:   OriginFile,
			wantFound: false,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			tc.setup(t, root)

			rel, found := Resolve(root, OriginFile, LegacyOriginFile)
			if rel != tc.wantRel || found != tc.wantFound {
				t.Fatalf("Resolve() = (%q, %v), want (%q, %v)", rel, found, tc.wantRel, tc.wantFound)
			}

			// 读取命中的那份，确认双存时取的确实是新文件内容。
			if found {
				raw, err := os.ReadFile(filepath.Join(root, rel))
				if err != nil {
					t.Fatalf("读取命中文件 %s: %v", rel, err)
				}
				want := newContent
				if rel == LegacyOriginFile {
					want = legacyContent
				}
				if string(raw) != want {
					t.Fatalf("命中文件内容 = %q, want %q", string(raw), want)
				}
			}
		})
	}
}

func TestMigrateLegacy(t *testing.T) {
	t.Run("仅旧搬运且字节相同", func(t *testing.T) {
		root := t.TempDir()
		content := "engines-payload\nbytes"
		writeRepoFile(t, root, LegacyEnginesFile, content)

		if err := MigrateLegacy(root, EnginesFile, LegacyEnginesFile); err != nil {
			t.Fatalf("MigrateLegacy() = %v, want nil", err)
		}
		raw, err := os.ReadFile(filepath.Join(root, EnginesFile))
		if err != nil {
			t.Fatalf("读取新路径: %v", err)
		}
		if string(raw) != content {
			t.Fatalf("新路径内容 = %q, want %q", string(raw), content)
		}
		mustNotExist(t, filepath.Join(root, LegacyEnginesFile))
	})

	t.Run("双存新保留旧删", func(t *testing.T) {
		root := t.TempDir()
		writeRepoFile(t, root, EnginesFile, "new-content")
		writeRepoFile(t, root, LegacyEnginesFile, "legacy-content")

		if err := MigrateLegacy(root, EnginesFile, LegacyEnginesFile); err != nil {
			t.Fatalf("MigrateLegacy() = %v, want nil", err)
		}
		raw, err := os.ReadFile(filepath.Join(root, EnginesFile))
		if err != nil {
			t.Fatalf("读取新路径: %v", err)
		}
		if string(raw) != "new-content" {
			t.Fatalf("新路径内容 = %q, want %q", string(raw), "new-content")
		}
		mustNotExist(t, filepath.Join(root, LegacyEnginesFile))
	})

	t.Run("均无无事且不建目录", func(t *testing.T) {
		root := t.TempDir()

		if err := MigrateLegacy(root, EnginesFile, LegacyEnginesFile); err != nil {
			t.Fatalf("MigrateLegacy() = %v, want nil", err)
		}
		mustNotExist(t, filepath.Join(root, Dir))
	})
}

func TestEnsureIgnoredDirWritesGitignoreOnce(t *testing.T) {
	root := t.TempDir()

	if err := EnsureIgnoredDir(root, BackupDir); err != nil {
		t.Fatalf("EnsureIgnoredDir() = %v, want nil", err)
	}
	gitignore := filepath.Join(root, BackupDir, ".gitignore")
	raw, err := os.ReadFile(gitignore)
	if err != nil {
		t.Fatalf("读取 .gitignore: %v", err)
	}
	if string(raw) != "*\n" {
		t.Fatalf(".gitignore 内容 = %q, want %q", string(raw), "*\n")
	}

	// 手改已有内容，二次调用不得覆盖。
	if err := os.WriteFile(gitignore, []byte("custom\n"), 0o644); err != nil {
		t.Fatalf("改写 .gitignore: %v", err)
	}
	if err := EnsureIgnoredDir(root, BackupDir); err != nil {
		t.Fatalf("二次 EnsureIgnoredDir() = %v, want nil", err)
	}
	raw, err = os.ReadFile(gitignore)
	if err != nil {
		t.Fatalf("二次读取 .gitignore: %v", err)
	}
	if string(raw) != "custom\n" {
		t.Fatalf("二次调用后 .gitignore 内容 = %q, want 保持 %q", string(raw), "custom\n")
	}
}
