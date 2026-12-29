package handler

import (
	"errors"
	"fmt"
	"net/http"
	"os/exec"
	"runtime"
	"strings"

	"github.com/gin-gonic/gin"
)

func (h *Handler) OpenFilePicker(c *gin.Context) {
	multiple := c.Query("multiple") == "true"
	directory := c.Query("directory") == "true"
	extensions := parsePickerExtensions(c.Query("extensions"))

	// Determine title on Backend side
	title := "Choose File"
	if directory {
		title = "Choose Folder"
	} else if multiple {
		title = "Choose Files"
	}

	var files []string
	var status string
	var err error

	switch runtime.GOOS {
	case "darwin":
		files, status, err = openPickerMac(multiple, directory, title, extensions)
	case "windows":
		files, status, err = openPickerWindows(multiple, directory, title, extensions)
	case "linux":
		files, status, err = openPickerLinux(multiple, directory, title, extensions)
	default:
		status = "error"
		files = []string{fmt.Sprintf("unsupported operating system: %s", runtime.GOOS)}
	}

	if err != nil && status == "" {
		status = "error"
		files = []string{err.Error()}
	}

	isOk := status == "ok" || status == "canceled"

	c.JSON(http.StatusOK, gin.H{
		"ok":     isOk,
		"status": status,
		"data":   files,
	})
}

func parsePickerExtensions(raw string) []string {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	var out []string
	seen := make(map[string]struct{})
	for _, part := range strings.Split(raw, ",") {
		ext := strings.ToLower(strings.TrimPrefix(strings.TrimSpace(part), "."))
		if ext == "" {
			continue
		}
		valid := true
		for _, r := range ext {
			if !((r >= 'a' && r <= 'z') || (r >= '0' && r <= '9')) {
				valid = false
				break
			}
		}
		if !valid {
			continue
		}
		if _, ok := seen[ext]; !ok {
			seen[ext] = struct{}{}
			out = append(out, ext)
		}
	}
	return out
}

func macOSFileTypes(extensions []string) []string {
	utiMap := map[string]string{
		"json": "public.json",
		"txt":  "public.plain-text",
		"csv":  "public.comma-separated-values-text",
		"xml":  "public.xml",
		"yaml": "public.yaml",
		"yml":  "public.yaml",
		"html": "public.html",
		"pdf":  "com.adobe.pdf",
		"zip":  "public.zip-archive",
		"png":  "public.png",
		"jpg":  "public.jpeg",
		"jpeg": "public.jpeg",
		"webp": "org.webmproject.webp",
		"gif":  "com.compuserve.gif",
		"svg":  "public.svg-image",
		"mp3":  "public.mp3",
		"wav":  "com.microsoft.waveform-audio",
		"m4a":  "public.mpeg-4-audio",
		"aac":  "public.aac-audio",
		"mp4":  "public.mpeg-4",
		"mov":  "com.apple.quicktime-movie",
		"mkv":  "org.matroska.mkv",
	}

	var out []string
	seen := make(map[string]struct{})
	for _, ext := range extensions {
		val := ext
		if uti, ok := utiMap[ext]; ok {
			val = uti
		}
		if _, ok := seen[val]; !ok {
			seen[val] = struct{}{}
			out = append(out, val)
		}
	}
	return out
}

func openPickerMac(multiple bool, directory bool, title string, extensions []string) ([]string, string, error) {
	cmdType := "file"
	if directory {
		cmdType = "folder"
	}

	typeClause := ""
	if !directory && len(extensions) > 0 {
		types := macOSFileTypes(extensions)
		quoted := make([]string, len(types))
		for i, t := range types {
			quoted[i] = fmt.Sprintf(`"%s"`, t)
		}
		typeClause = fmt.Sprintf(" of type {%s}", strings.Join(quoted, ", "))
	}

	script := fmt.Sprintf(`POSIX path of (choose %s with prompt "%s"%s)`, cmdType, title, typeClause)
	if multiple {
		script = fmt.Sprintf(`
		set theItems to choose %s with prompt "%s"%s with multiple selections allowed
		set resultPaths to ""
		repeat with anItem in theItems
			set resultPaths to resultPaths & POSIX path of anItem & "\n"
		end repeat
		return resultPaths
		`, cmdType, title, typeClause)
	}
	cmd := exec.Command("osascript", "-e", script)
	out, err := cmd.Output()
	if err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) && exitErr.ExitCode() == 1 {
			return nil, "canceled", nil
		}
		return nil, "error", err
	}

	output := strings.TrimSpace(string(out))
	if output == "" {
		return []string{}, "ok", nil
	}

	paths := strings.Split(output, "\n")
	var finalPaths []string
	for _, p := range paths {
		if strings.TrimSpace(p) != "" {
			finalPaths = append(finalPaths, strings.TrimSpace(p))
		}
	}

	return finalPaths, "ok", nil
}

func openPickerWindows(multiple bool, directory bool, title string, extensions []string) ([]string, string, error) {
	if directory {
		// FolderBrowserDialog doesn't support multiple selection easily in standard Forms
		psScript := fmt.Sprintf(`
		Add-Type -AssemblyName System.Windows.Forms
		$f = New-Object System.Windows.Forms.FolderBrowserDialog
		$f.Description = "%s"
		if ($f.ShowDialog() -eq [System.Windows.Forms.DialogResult]::OK) {
			$f.SelectedPath
		} else {
			"__CANCELED__"
		}
		`, title)
		cmd := exec.Command("powershell", "-NoProfile", "-NonInteractive", "-Command", psScript)
		out, err := cmd.Output()
		if err != nil {
			return nil, "error", err
		}
		result := strings.TrimSpace(string(out))
		if result == "__CANCELED__" || result == "" {
			return nil, "canceled", nil
		}
		return []string{result}, "ok", nil
	}

	multiFlag := "$false"
	resultLine := "$f.FileName"
	if multiple {
		multiFlag = "$true"
		resultLine = "$f.FileNames | ForEach-Object { $_ }"
	}

	filter := "All Files (*.*)|*.*"
	if len(extensions) > 0 {
		patterns := make([]string, len(extensions))
		for i, ext := range extensions {
			patterns[i] = "*." + ext
		}
		joined := strings.Join(patterns, ";")
		filter = fmt.Sprintf("Allowed Files (%s)|%s|All Files (*.*)|*.*", joined, joined)
	}

	psScript := fmt.Sprintf(`
	Add-Type -AssemblyName System.Windows.Forms
	$f = New-Object System.Windows.Forms.OpenFileDialog
	$f.Filter = "%s"
	$f.Title = "%s"
	$f.ShowHelp = $true
	$f.Multiselect = %s
	if ($f.ShowDialog() -eq [System.Windows.Forms.DialogResult]::OK) {
		%s
	} else {
		"__CANCELED__"
	}
	`, filter, title, multiFlag, resultLine)
	cmd := exec.Command("powershell", "-NoProfile", "-NonInteractive", "-Command", psScript)
	out, err := cmd.Output()
	if err != nil {
		return nil, "error", err
	}
	result := strings.TrimSpace(string(out))
	if result == "__CANCELED__" || result == "" {
		return nil, "canceled", nil
	}

	paths := strings.Split(result, "\r\n")
	var finalPaths []string
	for _, p := range paths {
		if strings.TrimSpace(p) != "" {
			finalPaths = append(finalPaths, strings.TrimSpace(p))
		}
	}
	return finalPaths, "ok", nil
}

func openPickerLinux(multiple bool, directory bool, title string, extensions []string) ([]string, string, error) {
	if _, err := exec.LookPath("zenity"); err == nil {
		args := []string{"--file-selection", fmt.Sprintf("--title=%s", title)}
		if directory {
			args = append(args, "--directory")
		} else if len(extensions) > 0 {
			patterns := make([]string, len(extensions))
			for i, ext := range extensions {
				patterns[i] = "*." + ext
			}
			args = append(args, fmt.Sprintf("--file-filter=Allowed files | %s", strings.Join(patterns, " ")))
		}
		if multiple {
			args = append(args, "--multiple", "--separator=\n")
		}
		cmd := exec.Command("zenity", args...)
		out, err := cmd.Output()
		if err != nil {
			return nil, "canceled", nil
		}
		return linuxPickerPaths(out), "ok", nil
	}

	if _, err := exec.LookPath("kdialog"); err == nil {
		cmdName := "--getopenfilename"
		filter := "All Files (*)"
		if directory {
			cmdName = "--getexistingdirectory"
		} else if len(extensions) > 0 {
			patterns := make([]string, len(extensions))
			for i, ext := range extensions {
				patterns[i] = "*." + ext
			}
			filter = strings.Join(patterns, " ")
		}
		args := []string{cmdName, ".", filter, fmt.Sprintf("--title=%s", title)}
		if multiple && !directory { // kdialog directory picker usually doesn't support multiple
			args = append(args, "--multiple")
		}
		cmd := exec.Command("kdialog", args...)
		out, err := cmd.Output()
		if err != nil {
			return nil, "canceled", nil
		}
		return linuxPickerPaths(out), "ok", nil
	}

	return nil, "error", fmt.Errorf("NATIVE_PICKER_NOT_FOUND: Zenity or KDialog is required for native file picking on Linux. Please install it first.")
}

func linuxPickerPaths(out []byte) []string {
	output := strings.TrimSpace(string(out))
	if output == "" {
		return []string{}
	}
	return strings.Split(output, "\n")
}
