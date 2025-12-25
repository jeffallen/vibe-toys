package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

const (
	RESET  = "\033[0m"
	GREEN  = "\033[32m"
	YELLOW = "\033[33m"
	RED    = "\033[31m"
	CYAN   = "\033[36m"
	BOLD   = "\033[1m"
	DIM    = "\033[2m"
)

type Extent struct {
	LogicalStart  int64
	LogicalEnd    int64
	PhysicalStart int64
	PhysicalEnd   int64
	Length        int64
}

type FileInfo struct {
	Path       string
	Extents    int
	Blocks     int
	FragScore  float64 // extents per 1000 blocks
	ExtentList []Extent
	Size       int64
}

type DiskStats struct {
	TotalFiles      int
	FragmentedFiles int
	TotalExtents    int
	TotalBlocks     int
	AvgExtents      float64
	MaxExtents      int
	MaxExtentsFile  string
	Files           []FileInfo
}

var (
	showDetails  bool
	showBlockMap bool
	topN         int
	quietMode    bool
	webMode      bool
	webPort      string
)

func main() {
	// Parse flags
	for i, arg := range os.Args {
		switch arg {
		case "-d", "--details":
			showDetails = true
		case "-b", "--blockmap":
			showBlockMap = true
		case "-q", "--quiet":
			quietMode = true
		case "-w", "--web":
			webMode = true
		case "-p", "--port":
			if i+1 < len(os.Args) {
				webPort = os.Args[i+1]
			}
		case "-n":
			if i+1 < len(os.Args) {
				topN, _ = strconv.Atoi(os.Args[i+1])
			}
		case "-h", "--help":
			printUsage()
			os.Exit(0)
		}
	}
	if topN == 0 {
		topN = 10
	}
	if webPort == "" {
		webPort = "8000"
	}

	if webMode {
		startWebServer()
		return
	}

	if !quietMode {
		printBanner()
	}

	// Find the path argument (non-flag)
	var targetPath string
	for i := 1; i < len(os.Args); i++ {
		arg := os.Args[i]
		if !strings.HasPrefix(arg, "-") {
			if os.Args[i-1] != "-n" {
				targetPath = arg
				break
			}
		}
	}

	if targetPath == "" {
		printUsage()
		os.Exit(1)
	}

	// Check if filefrag is available
	if _, err := exec.LookPath("filefrag"); err != nil {
		fmt.Printf("%sError:%s filefrag command not found. Install e2fsprogs.%s\n", RED, RESET, RESET)
		os.Exit(1)
	}

	info, err := os.Stat(targetPath)
	if err != nil {
		fmt.Printf("%sError:%s %v%s\n", RED, RESET, err, RESET)
		os.Exit(1)
	}

	var stats DiskStats
	if info.IsDir() {
		fmt.Printf("%sScanning directory:%s %s\n\n", CYAN, RESET, targetPath)
		stats = analyzeDirectory(targetPath)
	} else {
		fmt.Printf("%sAnalyzing file:%s %s\n\n", CYAN, RESET, targetPath)
		stats = analyzeFile(targetPath)
		if showDetails || showBlockMap {
			printFileDetails(stats.Files[0])
		}
	}

	printStats(stats)
	printFragmentationMap(stats)
	printTopFragmented(stats, topN)

	if showBlockMap && info.IsDir() {
		printDiskBlockMap(stats)
	}
}

func printUsage() {
	fmt.Printf("%sUsage:%s %s [options] <path>%s\n\n", CYAN, RESET, os.Args[0], RESET)
	fmt.Printf("Analyzes ext4 filesystem fragmentation at the given path.\n\n")
	fmt.Printf("%sOptions:%s\n", BOLD, RESET)
	fmt.Printf("  -d, --details    Show detailed extent information for files\n")
	fmt.Printf("  -b, --blockmap   Show physical block layout visualization\n")
	fmt.Printf("  -n <num>         Show top N fragmented files (default: 10)\n")
	fmt.Printf("  -q, --quiet      Skip banner\n")
	fmt.Printf("  -w, --web        Start web server with visual interface\n")
	fmt.Printf("  -p, --port       Web server port (default: 8000)\n")
	fmt.Printf("  -h, --help       Show this help\n")
}

func printBanner() {
	banner := `
╔════════════════════════════════════════════════════════════════╗
║  ████████╗███████╗██╗     ███╗   ██╗███████╗████████╗          ║
║  ╚══██╔══╝██╔════╝██║     ████╗  ██║██╔════╝╚══██╔══╝          ║
║     ██║   █████╗  ██║     ██╔██╗ ██║█████╗     ██║             ║
║     ██║   ██╔══╝  ██║     ██║╚██╗██║██╔══╝     ██║             ║
║     ██║   ███████╗███████╗██║ ╚████║███████╗   ██║             ║
║     ╚═╝   ╚══════╝╚══════╝╚═╝  ╚═══╝╚══════╝   ╚═╝             ║
║            ██████╗ ██╗███████╗██╗  ██╗                         ║
║            ██╔══██╗██║██╔════╝██║ ██╔╝                         ║
║            ██║  ██║██║███████╗█████╔╝                          ║
║            ██║  ██║██║╚════██║██╔═██╗                          ║
║            ██████╔╝██║███████║██║  ██╗                         ║
║            ╚═════╝ ╚═╝╚══════╝╚═╝  ╚═╝                         ║
║                                                                ║
║           [ EXT4 FRAGMENTATION ANALYZER v1.0 ]                 ║
╚════════════════════════════════════════════════════════════════╝
`
	fmt.Printf("%s%s%s\n", GREEN, banner, RESET)
}

func analyzeFile(path string) DiskStats {
	fi := getFileFragInfo(path)
	stats := DiskStats{
		TotalFiles:   1,
		TotalExtents: fi.Extents,
		TotalBlocks:  fi.Blocks,
		AvgExtents:   float64(fi.Extents),
		MaxExtents:   fi.Extents,
		MaxExtentsFile: path,
		Files:        []FileInfo{fi},
	}
	if fi.Extents > 1 {
		stats.FragmentedFiles = 1
	}
	return stats
}

func analyzeDirectory(dirPath string) DiskStats {
	var stats DiskStats
	var files []FileInfo

	fileCount := 0
	err := filepath.Walk(dirPath, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return nil // skip errors
		}
		if info.IsDir() {
			return nil
		}
		if !info.Mode().IsRegular() {
			return nil
		}
		if info.Size() == 0 {
			return nil
		}

		fileCount++
		if fileCount%100 == 0 {
			fmt.Fprintf(os.Stderr, "\r%sScanned %d files...%s", DIM, fileCount, RESET)
		}

		fi := getFileFragInfo(path)
		if fi.Extents > 0 {
			files = append(files, fi)
			stats.TotalFiles++
			stats.TotalExtents += fi.Extents
			stats.TotalBlocks += fi.Blocks
			if fi.Extents > 1 {
				stats.FragmentedFiles++
			}
			if fi.Extents > stats.MaxExtents {
				stats.MaxExtents = fi.Extents
				stats.MaxExtentsFile = path
			}
		}
		return nil
	})

	fmt.Fprintf(os.Stderr, "\r%s%s\r", strings.Repeat(" ", 40), RESET) // clear line

	if err != nil {
		fmt.Printf("%sWarning:%s %v%s\n", YELLOW, RESET, err, RESET)
	}

	if stats.TotalFiles > 0 {
		stats.AvgExtents = float64(stats.TotalExtents) / float64(stats.TotalFiles)
	}
	stats.Files = files

	return stats
}

func getFileFragInfo(path string) FileInfo {
	cmd := exec.Command("filefrag", "-v", path)
	output, err := cmd.Output()
	if err != nil {
		return FileInfo{Path: path}
	}

	lines := strings.Split(string(output), "\n")
	var extents, blocks int
	var extentList []Extent

	// Parse filefrag output
	extentRe := regexp.MustCompile(`(\d+)\s+extents? found`)
	// Parse extent lines: ext logical physical expected length flags
	// Format:  0:        0..       0:       2650..      2650:      1:
	extentLineRe := regexp.MustCompile(`^\s*(\d+):\s+(\d+)\.\.\s*(\d+):\s+(\d+)\.\.\s*(\d+):\s+(\d+):`)

	for _, line := range lines {
		if match := extentRe.FindStringSubmatch(line); match != nil {
			extents, _ = strconv.Atoi(match[1])
		}
		if match := extentLineRe.FindStringSubmatch(line); match != nil {
			logStart, _ := strconv.ParseInt(match[2], 10, 64)
			logEnd, _ := strconv.ParseInt(match[3], 10, 64)
			physStart, _ := strconv.ParseInt(match[4], 10, 64)
			physEnd, _ := strconv.ParseInt(match[5], 10, 64)
			length, _ := strconv.ParseInt(match[6], 10, 64)
			extentList = append(extentList, Extent{
				LogicalStart:  logStart,
				LogicalEnd:    logEnd,
				PhysicalStart: physStart,
				PhysicalEnd:   physEnd,
				Length:        length,
			})
		}
	}

	// Get block count from file size
	var size int64
	info, err := os.Stat(path)
	if err == nil {
		blocks = int((info.Size() + 4095) / 4096) // assume 4k blocks
		size = info.Size()
	}

	var fragScore float64
	if blocks > 0 {
		fragScore = float64(extents) / float64(blocks) * 1000
	}

	return FileInfo{
		Path:       path,
		Extents:    extents,
		Blocks:     blocks,
		FragScore:  fragScore,
		ExtentList: extentList,
		Size:       size,
	}
}

func printStats(stats DiskStats) {
	fmt.Printf("%s╔══════════════════════════════════════════════════════════════╗%s\n", CYAN, RESET)
	fmt.Printf("%s║                    FRAGMENTATION REPORT                       ║%s\n", CYAN, RESET)
	fmt.Printf("%s╚══════════════════════════════════════════════════════════════╝%s\n\n", CYAN, RESET)

	fragPercent := 0.0
	if stats.TotalFiles > 0 {
		fragPercent = float64(stats.FragmentedFiles) / float64(stats.TotalFiles) * 100
	}

	// Determine health color
	healthColor := GREEN
	healthStatus := "EXCELLENT"
	if fragPercent > 30 {
		healthColor = YELLOW
		healthStatus = "MODERATE"
	}
	if fragPercent > 60 {
		healthColor = RED
		healthStatus = "NEEDS ATTENTION"
	}

	fmt.Printf("  %s┌─ Summary ─────────────────────────────────────────┐%s\n", DIM, RESET)
	fmt.Printf("  %s│%s  Total Files Analyzed:  %s%-26d%s%s│%s\n", DIM, RESET, BOLD, stats.TotalFiles, RESET, DIM, RESET)
	fmt.Printf("  %s│%s  Fragmented Files:      %s%-26d%s%s│%s\n", DIM, RESET, YELLOW, stats.FragmentedFiles, RESET, DIM, RESET)
	fmt.Printf("  %s│%s  Total Extents:         %s%-26d%s%s│%s\n", DIM, RESET, BOLD, stats.TotalExtents, RESET, DIM, RESET)
	fmt.Printf("  %s│%s  Total Blocks:          %s%-26d%s%s│%s\n", DIM, RESET, BOLD, stats.TotalBlocks, RESET, DIM, RESET)
	fmt.Printf("  %s│%s  Average Extents/File:  %s%-26.2f%s%s│%s\n", DIM, RESET, BOLD, stats.AvgExtents, RESET, DIM, RESET)
	fmt.Printf("  %s│%s  Max Extents (single):  %s%-26d%s%s│%s\n", DIM, RESET, RED, stats.MaxExtents, RESET, DIM, RESET)
	fmt.Printf("  %s└───────────────────────────────────────────────────┘%s\n\n", DIM, RESET)

	fmt.Printf("  %sFragmentation Level:%s  %s%.1f%%%s\n", BOLD, RESET, healthColor, fragPercent, RESET)
	fmt.Printf("  %sDisk Health:%s          %s%s%s\n\n", BOLD, RESET, healthColor, healthStatus, RESET)
}

func printFragmentationMap(stats DiskStats) {
	if len(stats.Files) == 0 {
		return
	}

	fmt.Printf("%s╔══════════════════════════════════════════════════════════════╗%s\n", CYAN, RESET)
	fmt.Printf("%s║                    FRAGMENTATION MAP                          ║%s\n", CYAN, RESET)
	fmt.Printf("%s╚══════════════════════════════════════════════════════════════╝%s\n\n", CYAN, RESET)

	// Create a visual map - each character represents a "bucket" of files
	mapWidth := 64
	buckets := make([]float64, mapWidth)
	bucketCounts := make([]int, mapWidth)

	for i, f := range stats.Files {
		bucketIdx := (i * mapWidth) / len(stats.Files)
		if bucketIdx >= mapWidth {
			bucketIdx = mapWidth - 1
		}
		buckets[bucketIdx] += float64(f.Extents)
		bucketCounts[bucketIdx]++
	}

	// Normalize to average extents per bucket
	for i := range buckets {
		if bucketCounts[i] > 0 {
			buckets[i] /= float64(bucketCounts[i])
		}
	}

	// Print the map
	fmt.Printf("  ")
	for _, avg := range buckets {
		char := "█"
		color := GREEN
		if avg > 2 {
			color = YELLOW
		}
		if avg > 5 {
			color = RED
		}
		if avg == 0 {
			char = "░"
			color = DIM
		}
		fmt.Printf("%s%s%s", color, char, RESET)
	}
	fmt.Printf("\n\n")

	fmt.Printf("  Legend: %s█%s Good (1-2 extents)  ", GREEN, RESET)
	fmt.Printf("%s█%s Moderate (3-5)  ", YELLOW, RESET)
	fmt.Printf("%s█%s Fragmented (>5)%s\n\n", RED, RESET, RESET)
}

func printTopFragmented(stats DiskStats, n int) {
	if len(stats.Files) == 0 {
		return
	}

	// Sort by extents descending
	sorted := make([]FileInfo, len(stats.Files))
	copy(sorted, stats.Files)
	sort.Slice(sorted, func(i, j int) bool {
		return sorted[i].Extents > sorted[j].Extents
	})

	fmt.Printf("%s╔══════════════════════════════════════════════════════════════╗%s\n", CYAN, RESET)
	fmt.Printf("%s║                 TOP FRAGMENTED FILES                          ║%s\n", CYAN, RESET)
	fmt.Printf("%s╚══════════════════════════════════════════════════════════════╝%s\n\n", CYAN, RESET)

	count := n
	if count > len(sorted) {
		count = len(sorted)
	}

	for i := 0; i < count; i++ {
		f := sorted[i]
		if f.Extents <= 1 {
			break
		}

		color := GREEN
		if f.Extents > 5 {
			color = YELLOW
		}
		if f.Extents > 20 {
			color = RED
		}

		// Truncate path if too long
		path := f.Path
		if len(path) > 45 {
			path = "..." + path[len(path)-42:]
		}

		fmt.Printf("  %s%3d.%s %-45s %s%4d extents%s\n",
			DIM, i+1, RESET, path, color, f.Extents, RESET)
		
		if showDetails && len(f.ExtentList) > 0 {
			printExtentBar(f)
		}
	}
	fmt.Println()
}

func printFileDetails(f FileInfo) {
	fmt.Printf("%s╔══════════════════════════════════════════════════════════════╗%s\n", CYAN, RESET)
	fmt.Printf("%s║                    FILE EXTENT DETAILS                        ║%s\n", CYAN, RESET)
	fmt.Printf("%s╚══════════════════════════════════════════════════════════════╝%s\n\n", CYAN, RESET)

	fmt.Printf("  %sFile:%s %s\n", BOLD, RESET, f.Path)
	fmt.Printf("  %sSize:%s %s (%d blocks)\n", BOLD, RESET, formatBytes(f.Size), f.Blocks)
	fmt.Printf("  %sExtents:%s %d\n\n", BOLD, RESET, f.Extents)

	if len(f.ExtentList) > 0 {
		fmt.Printf("  %s┌─────────────────────────────────────────────────────────┐%s\n", DIM, RESET)
		fmt.Printf("  %s│ Ext │  Logical Blocks    │  Physical Blocks   │ Length │%s\n", DIM, RESET)
		fmt.Printf("  %s├─────────────────────────────────────────────────────────┤%s\n", DIM, RESET)
		
		for i, ext := range f.ExtentList {
			fmt.Printf("  %s│%s %3d %s│%s %8d..%-8d %s│%s %8d..%-8d %s│%s %6d %s│%s\n",
				DIM, RESET, i, DIM, RESET,
				ext.LogicalStart, ext.LogicalEnd, DIM, RESET,
				ext.PhysicalStart, ext.PhysicalEnd, DIM, RESET,
				ext.Length, DIM, RESET)
		}
		fmt.Printf("  %s└─────────────────────────────────────────────────────────┘%s\n\n", DIM, RESET)
		
		// Print visual extent map
		printExtentBar(f)
		fmt.Println()
	}
}

func printExtentBar(f FileInfo) {
	if len(f.ExtentList) == 0 {
		return
	}

	barWidth := 50
	var totalBlocks int64
	for _, ext := range f.ExtentList {
		totalBlocks += ext.Length
	}

	if totalBlocks == 0 {
		return
	}

	fmt.Printf("       ")
	colors := []string{GREEN, YELLOW, RED, CYAN, "\033[35m"} // green, yellow, red, cyan, magenta
	
	for i, ext := range f.ExtentList {
		width := int(float64(ext.Length) / float64(totalBlocks) * float64(barWidth))
		if width < 1 {
			width = 1
		}
		color := colors[i%len(colors)]
		fmt.Printf("%s%s%s", color, strings.Repeat("█", width), RESET)
	}
	fmt.Printf(" (%d extents)\n", len(f.ExtentList))
}

func printDiskBlockMap(stats DiskStats) {
	if len(stats.Files) == 0 {
		return
	}

	fmt.Printf("%s╔══════════════════════════════════════════════════════════════╗%s\n", CYAN, RESET)
	fmt.Printf("%s║                 PHYSICAL BLOCK DISTRIBUTION                   ║%s\n", CYAN, RESET)
	fmt.Printf("%s╚══════════════════════════════════════════════════════════════╝%s\n\n", CYAN, RESET)

	// Find physical block range
	var minBlock, maxBlock int64 = 1<<62, 0
	for _, f := range stats.Files {
		for _, ext := range f.ExtentList {
			if ext.PhysicalStart < minBlock {
				minBlock = ext.PhysicalStart
			}
			if ext.PhysicalEnd > maxBlock {
				maxBlock = ext.PhysicalEnd
			}
		}
	}

	if maxBlock <= minBlock {
		return
	}

	// Create block map (64 columns)
	mapWidth := 64
	blockRange := maxBlock - minBlock + 1
	bucketSize := blockRange / int64(mapWidth)
	if bucketSize < 1 {
		bucketSize = 1
	}

	// Count file extents per bucket
	buckets := make([]int, mapWidth)
	for _, f := range stats.Files {
		for _, ext := range f.ExtentList {
			for block := ext.PhysicalStart; block <= ext.PhysicalEnd; block++ {
				idx := int((block - minBlock) / bucketSize)
				if idx >= mapWidth {
					idx = mapWidth - 1
				}
				buckets[idx]++
			}
		}
	}

	// Find max for scaling
	maxCount := 1
	for _, c := range buckets {
		if c > maxCount {
			maxCount = c
		}
	}

	// Print vertical bar chart (8 rows)
	height := 8
	for row := height; row > 0; row-- {
		fmt.Printf("  ")
		for _, count := range buckets {
			level := float64(count) / float64(maxCount) * float64(height)
			if level >= float64(row) {
				color := GREEN
				if level > float64(height)*0.5 {
					color = YELLOW
				}
				if level > float64(height)*0.8 {
					color = RED
				}
				fmt.Printf("%s█%s", color, RESET)
			} else if level >= float64(row)-0.5 {
				fmt.Printf("%s▄%s", DIM, RESET)
			} else {
				fmt.Printf(" ")
			}
		}
		fmt.Printf("\n")
	}
	
	fmt.Printf("  %s%s%s\n", DIM, strings.Repeat("─", mapWidth), RESET)
	fmt.Printf("  %sBlock range: %d - %d%s\n\n", DIM, minBlock, maxBlock, RESET)
}

func formatBytes(bytes int64) string {
	const unit = 1024
	if bytes < unit {
		return fmt.Sprintf("%d B", bytes)
	}
	div, exp := int64(unit), 0
	for n := bytes / unit; n >= unit; n /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %cB", float64(bytes)/float64(div), "KMGTPE"[exp])
}


func startWebServer() {
	fmt.Printf("%sTELNET DISK - Web Interface%s\n", GREEN, RESET)
	fmt.Printf("Starting server on port %s...\n\n", webPort)

	http.HandleFunc("/", handleIndex)
	http.HandleFunc("/api/scan", handleScan)
	http.HandleFunc("/api/file", handleFile)

	fmt.Printf("Access at: http://localhost:%s\n", webPort)
	err := http.ListenAndServe(":"+webPort, nil)
	if err != nil {
		fmt.Printf("%sError:%s %v\n", RED, RESET, err)
		os.Exit(1)
	}
}

func handleIndex(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/html")
	w.Write([]byte(indexHTML))
}

type APIResponse struct {
	Stats DiskStats `json:"stats"`
	Error string    `json:"error,omitempty"`
}

func handleScan(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")

	path := r.URL.Query().Get("path")
	if path == "" {
		path = "/"
	}

	info, err := os.Stat(path)
	if err != nil {
		json.NewEncoder(w).Encode(APIResponse{Error: err.Error()})
		return
	}

	var stats DiskStats
	if info.IsDir() {
		stats = analyzeDirectory(path)
	} else {
		stats = analyzeFile(path)
	}

	// Limit files in response for performance
	if len(stats.Files) > 100 {
		// Sort and keep top 100 most fragmented
		sort.Slice(stats.Files, func(i, j int) bool {
			return stats.Files[i].Extents > stats.Files[j].Extents
		})
		stats.Files = stats.Files[:100]
	}

	json.NewEncoder(w).Encode(APIResponse{Stats: stats})
}

func handleFile(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")

	path := r.URL.Query().Get("path")
	if path == "" {
		json.NewEncoder(w).Encode(map[string]string{"error": "path required"})
		return
	}

	fi := getFileFragInfo(path)
	json.NewEncoder(w).Encode(fi)
}

const indexHTML = `<!DOCTYPE html>
<html>
<head>
    <title>TELNET DISK - Fragmentation Analyzer</title>
    <meta charset="utf-8">
    <style>
        * { box-sizing: border-box; margin: 0; padding: 0; }
        body {
            background: #0a0a0a;
            color: #00ff00;
            font-family: 'Courier New', monospace;
            min-height: 100vh;
            padding: 20px;
        }
        .container { max-width: 1000px; margin: 0 auto; }
        .banner {
            text-align: center;
            margin-bottom: 30px;
            white-space: pre;
            font-size: 10px;
            line-height: 1.1;
            color: #00ff00;
            text-shadow: 0 0 10px #00ff00;
        }
        .panel {
            border: 1px solid #00ff00;
            margin: 20px 0;
            padding: 15px;
            background: rgba(0, 255, 0, 0.05);
            box-shadow: 0 0 10px rgba(0, 255, 0, 0.2);
        }
        .panel h2 {
            border-bottom: 1px solid #00ff00;
            padding-bottom: 10px;
            margin-bottom: 15px;
        }
        input[type="text"] {
            background: #0a0a0a;
            border: 1px solid #00ff00;
            color: #00ff00;
            padding: 10px;
            font-family: inherit;
            font-size: 16px;
            width: calc(100% - 100px);
        }
        button {
            background: #00ff00;
            border: none;
            color: #0a0a0a;
            padding: 10px 20px;
            font-family: inherit;
            font-size: 16px;
            cursor: pointer;
            font-weight: bold;
        }
        button:hover { background: #00cc00; }
        .stats-grid {
            display: grid;
            grid-template-columns: repeat(3, 1fr);
            gap: 15px;
        }
        .stat-box {
            text-align: center;
            padding: 15px;
            border: 1px solid #333;
        }
        .stat-value {
            font-size: 28px;
            font-weight: bold;
        }
        .stat-label { color: #888; font-size: 12px; }
        .good { color: #00ff00; }
        .moderate { color: #ffff00; }
        .bad { color: #ff0000; }
        .frag-map {
            display: flex;
            flex-wrap: wrap;
            gap: 2px;
            margin: 10px 0;
        }
        .frag-cell {
            width: 10px;
            height: 20px;
        }
        .file-list {
            max-height: 400px;
            overflow-y: auto;
        }
        .file-item {
            display: flex;
            justify-content: space-between;
            padding: 8px 0;
            border-bottom: 1px solid #222;
        }
        .file-path {
            overflow: hidden;
            text-overflow: ellipsis;
            white-space: nowrap;
            max-width: 70%;
        }
        .extent-bar {
            display: flex;
            height: 10px;
            margin-top: 5px;
        }
        .extent-segment { height: 100%; }
        .loading {
            text-align: center;
            padding: 40px;
            animation: blink 1s infinite;
        }
        @keyframes blink {
            50% { opacity: 0.5; }
        }
        .health-indicator {
            font-size: 48px;
            text-align: center;
            padding: 20px;
            text-shadow: 0 0 20px currentColor;
        }
        .block-map {
            display: flex;
            flex-direction: column;
            gap: 1px;
        }
        .block-row {
            display: flex;
            gap: 1px;
        }
        .block-cell {
            width: 8px;
            height: 15px;
            background: #111;
        }
    </style>
</head>
<body>
    <div class="container">
        <pre class="banner">
╔════════════════════════════════════════════════════════════════╗
║  ████████╗███████╗██╗     ███╗   ██╗███████╗████████╗          ║
║  ╚══██╔══╝██╔════╝██║     ████╗  ██║██╔════╝╚══██╔══╝          ║
║     ██║   █████╗  ██║     ██╔██╗ ██║█████╗     ██║             ║
║     ██║   ██╔══╝  ██║     ██║╚██╗██║██╔══╝     ██║             ║
║     ██║   ███████╗███████╗██║ ╚████║███████╗   ██║             ║
║     ╚═╝   ╚══════╝╚══════╝╚═╝  ╚═══╝╚══════╝   ╚═╝             ║
║            ██████╗ ██╗███████╗██╗  ██╗                         ║
║            ██╔══██╗██║██╔════╝██║ ██╔╝                         ║
║            ██║  ██║██║███████╗█████╔╝                          ║
║            ██║  ██║██║╚════██║██╔═██╗                          ║
║            ██████╔╝██║███████║██║  ██╗                         ║
║            ╚═════╝ ╚═╝╚══════╝╚═╝  ╚═╝                         ║
║                                                                ║
║           [ EXT4 FRAGMENTATION ANALYZER v1.0 ]                 ║
╚════════════════════════════════════════════════════════════════╝
        </pre>

        <div class="panel">
            <h2>▶ SCAN PATH</h2>
            <form id="scanForm">
                <input type="text" id="pathInput" value="/" placeholder="Enter path to scan...">
                <button type="submit">SCAN</button>
            </form>
        </div>

        <div id="results"></div>
    </div>

    <script>
        const form = document.getElementById('scanForm');
        const pathInput = document.getElementById('pathInput');
        const results = document.getElementById('results');

        form.addEventListener('submit', async (e) => {
            e.preventDefault();
            const path = pathInput.value;
            results.innerHTML = '<div class="loading">SCANNING... PLEASE WAIT</div>';

            try {
                const res = await fetch('/api/scan?path=' + encodeURIComponent(path));
                const data = await res.json();

                if (data.error) {
                    results.innerHTML = '<div class="panel bad">ERROR: ' + data.error + '</div>';
                    return;
                }

                renderResults(data.stats);
            } catch (err) {
                results.innerHTML = '<div class="panel bad">ERROR: ' + err.message + '</div>';
            }
        });

        function renderResults(stats) {
            const fragPercent = stats.TotalFiles > 0 
                ? (stats.FragmentedFiles / stats.TotalFiles * 100).toFixed(1) 
                : 0;
            
            let healthClass = 'good';
            let healthText = 'EXCELLENT';
            if (fragPercent > 30) { healthClass = 'moderate'; healthText = 'MODERATE'; }
            if (fragPercent > 60) { healthClass = 'bad'; healthText = 'NEEDS ATTENTION'; }

            let html = '';
            
            // Health indicator
            html += '<div class="panel">';
            html += '<h2>▶ DISK HEALTH</h2>';
            html += '<div class="health-indicator ' + healthClass + '">' + healthText + '</div>';
            html += '<div style="text-align:center" class="' + healthClass + '">Fragmentation: ' + fragPercent + '%</div>';
            html += '</div>';

            // Stats grid
            html += '<div class="panel"><h2>▶ STATISTICS</h2><div class="stats-grid">';
            html += statBox(stats.TotalFiles, 'Total Files');
            html += statBox(stats.FragmentedFiles, 'Fragmented', stats.FragmentedFiles > 0 ? 'moderate' : 'good');
            html += statBox(stats.TotalExtents, 'Total Extents');
            html += statBox(stats.TotalBlocks, 'Total Blocks');
            html += statBox(stats.AvgExtents.toFixed(2), 'Avg Extents/File');
            html += statBox(stats.MaxExtents, 'Max Extents', stats.MaxExtents > 10 ? 'bad' : 'good');
            html += '</div></div>';

            // Fragmentation map
            if (stats.Files && stats.Files.length > 0) {
                html += '<div class="panel"><h2>▶ FRAGMENTATION MAP</h2><div class="frag-map">';
                const files = stats.Files.slice().sort((a, b) => a.Path.localeCompare(b.Path));
                for (const f of files.slice(0, 100)) {
                    let color = '#00ff00';
                    if (f.Extents > 2) color = '#ffff00';
                    if (f.Extents > 5) color = '#ff0000';
                    html += '<div class="frag-cell" title="' + f.Path + ': ' + f.Extents + ' extents" style="background:' + color + '"></div>';
                }
                html += '</div>';
                html += '<div style="margin-top:10px;font-size:12px;color:#666">';
                html += '<span style="color:#00ff00">■</span> Good (1-2) ';
                html += '<span style="color:#ffff00">■</span> Moderate (3-5) ';
                html += '<span style="color:#ff0000">■</span> Fragmented (>5)';
                html += '</div></div>';
            }

            // Top fragmented files
            if (stats.Files && stats.Files.length > 0) {
                const sorted = stats.Files.slice().sort((a, b) => b.Extents - a.Extents).filter(f => f.Extents > 1);
                if (sorted.length > 0) {
                    html += '<div class="panel"><h2>▶ TOP FRAGMENTED FILES</h2><div class="file-list">';
                    for (const f of sorted.slice(0, 20)) {
                        let color = 'good';
                        if (f.Extents > 5) color = 'moderate';
                        if (f.Extents > 20) color = 'bad';
                        html += '<div class="file-item">';
                        html += '<span class="file-path">' + f.Path + '</span>';
                        html += '<span class="' + color + '">' + f.Extents + ' extents</span>';
                        html += '</div>';
                        if (f.ExtentList && f.ExtentList.length > 0) {
                            html += '<div class="extent-bar">';
                            const total = f.ExtentList.reduce((a, e) => a + e.Length, 0);
                            const colors = ['#00ff00', '#ffff00', '#ff0000', '#00ffff', '#ff00ff'];
                            for (let i = 0; i < f.ExtentList.length; i++) {
                                const pct = (f.ExtentList[i].Length / total * 100).toFixed(1);
                                html += '<div class="extent-segment" style="width:' + pct + '%;background:' + colors[i % colors.length] + '"></div>';
                            }
                            html += '</div>';
                        }
                    }
                    html += '</div></div>';
                }
            }

            results.innerHTML = html;
        }

        function statBox(value, label, colorClass = '') {
            return '<div class="stat-box"><div class="stat-value ' + colorClass + '">' + value + '</div><div class="stat-label">' + label + '</div></div>';
        }
    </script>
</body>
</html>
`
