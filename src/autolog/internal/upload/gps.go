package upload

// 編集前に読む: .claude/skills/autolog-gkill-api/SKILL.md（この領域で必ず守る条件の定義元）

import (
	"bytes"
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/xml"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/mt3hr/gkill_autolog/src/autolog/internal/gkillclient"
	"github.com/mt3hr/gkill_autolog/src/autolog/internal/i18n"
	"github.com/mt3hr/gkill_autolog/src/autolog/internal/ledger"
)

// gpxKeepDays は、送り終えた GPX を端末に残す日数。
// 収集アプリは直近の数日分（GpsPointStore.RETENTION_DAYS）を毎回作り直すので、それより長くする。
const gpxKeepDays = 14

// partialDayMargin は、日が変わってから点が書き出されるまでの猶予。
const partialDayMargin = time.Hour

const dayFormat = "20060102"

// gpxNamePattern は収集アプリが書く GPX の名前（端末の日付）。
var gpxNamePattern = regexp.MustCompile(`^\d{8}\.gpx$`)

// trackPoint は GPX の1点。緯度・経度・高度は書かれていた文字のまま持つ（数値に直して桁を変えない）。
type trackPoint struct {
	Latitude  string `xml:"lat,attr"`
	Longitude string `xml:"lon,attr"`
	Elevation string `xml:"ele"`
	Time      string `xml:"time"`

	at time.Time
}

// gpxFile は端末にある GPX 1つ。
type gpxFile struct {
	path string
	// day はこのファイルの日付が始まる時刻（端末のタイムゾーンの0時）。
	day    time.Time
	points []trackPoint
}

// sendGPS は位置情報を UTC の1日分ずつ送る。
//
// 端末の GPX は端末の日付で分かれているが、gkill は点の時刻を UTC の日付で分けて保存する。
// 端末の1日分をそのまま上書きで送ると、UTC では2日にまたがり、前日の分がその一部だけのファイルに置き換わる。
// そこで手元の全ファイルの点を UTC の日付で分け直し、中身が変わった日だけを上書きで送る。
func (u *Uploader) sendGPS(ctx context.Context, source Source) Result {
	files, err := readGPXFiles(source.Dir)
	if err != nil {
		return Result{Failed: 1, Error: err.Error()}
	}
	if len(files) == 0 {
		return Result{}
	}

	days := splitByUTCDay(files)
	names := make([]string, 0, len(days))
	for name := range days {
		names = append(names, name)
	}
	slices.Sort(names)

	var result Result
	for i, name := range names {
		if u.outOfTime(ctx) || result.Failed >= maxConsecutiveFailures {
			result.Remaining = len(names) - i + result.Failed
			return result
		}
		sent, err := u.sendGPSDay(ctx, source, name, days[name], files[0].day)
		if err != nil {
			u.Logger.Warn("位置情報を送れなかった。次回やり直す", "day", name, "error", err)
			result.Failed++
			result.Remaining++
			result.Error = err.Error()
			continue
		}
		if sent {
			result.Sent++
		}
	}
	if result.Failed == 0 {
		u.removeOldGPX(files)
	}
	return result
}

// sendGPSDay は UTC の1日分を送る。前に送った中身と同じなら送らない。
// oldest は手元に残っているいちばん古い GPX の始まりの時刻で、これより前の点は端末に残っていない。
func (u *Uploader) sendGPSDay(ctx context.Context, source Source, day string, points []trackPoint, oldest time.Time) (bool, error) {
	key := ledger.UploadKey{Target: u.Target, RepName: source.Rep, Name: day + ".gpx"}
	previous, hasPrevious, err := u.Ledger.LoadUpload(ctx, key)
	if err != nil {
		return false, err
	}

	content := renderGPX(day, points)
	sum := sha256.Sum256(content)
	hash := hex.EncodeToString(sum[:])

	dayStart, err := time.Parse(dayFormat, day)
	if err != nil {
		return false, err
	}
	conflict := gkillclient.ConflictOverride
	if dayStart.Before(oldest) {
		// 1日の途中からしか手元に無い。
		if hasPrevious {
			// 前にそろった内容か、同じ途中からの内容を送っている。上書きすると短くなる。
			return false, nil
		}
		// 使い始めた日。アプリを入れ直したときは gkill に全体が残っていることがあるので、上書きはしない。
		// 上書きで送り直せないので、その日が終わって点が増えなくなってから1度だけ送る。
		if u.Now().Before(dayStart.Add(24*time.Hour + partialDayMargin)) {
			return false, nil
		}
		conflict = gkillclient.ConflictRename
	}
	if hasPrevious && (previous.Hash == hash || len(points) < previous.Points) {
		// 点は増えるだけなので、減っているのは手元のファイルが欠けたとき。短い内容で上書きしない。
		return false, nil
	}

	if err := u.Client.UploadGPX(ctx, source.Rep, key.Name, content, u.Now(), conflict); err != nil {
		return false, err
	}
	return true, u.Ledger.SaveUpload(ctx, key, ledger.Upload{State: ledger.UploadDone, Hash: hash, Points: len(points)})
}

// removeOldGPX は、送り終えて作り直されることもない古い GPX を端末から消す。
func (u *Uploader) removeOldGPX(files []gpxFile) {
	limit := u.Now().AddDate(0, 0, -gpxKeepDays)
	for _, file := range files {
		if !file.day.Before(limit) {
			continue
		}
		if err := os.Remove(file.path); err != nil && !errors.Is(err, fs.ErrNotExist) {
			u.Logger.Warn("送り終えた GPX を消せなかった", "path", file.path, "error", err)
		}
	}
}

// readGPXFiles は端末の GPX を日付の古い順に読む。
func readGPXFiles(dir string) ([]gpxFile, error) {
	entries, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, i18n.Error("UPLOAD_DIR_READ_FAILED", "path", dir, "err", err)
	}

	var files []gpxFile
	for _, entry := range entries {
		if !entry.Type().IsRegular() || !gpxNamePattern.MatchString(entry.Name()) {
			continue
		}
		day, err := time.ParseInLocation(dayFormat, strings.TrimSuffix(entry.Name(), ".gpx"), time.Local)
		if err != nil {
			continue
		}
		path := filepath.Join(dir, entry.Name())
		points, err := readGPX(path)
		if err != nil {
			// 1つでも読めないと、その日の点が欠けた内容で上書きしてしまう。全体を次回に回す。
			return nil, i18n.Error("UPLOAD_FILE_READ_FAILED", "path", path, "err", err)
		}
		files = append(files, gpxFile{path: path, day: day, points: points})
	}
	slices.SortFunc(files, func(a, b gpxFile) int { return a.day.Compare(b.day) })
	return files, nil
}

func readGPX(path string) ([]trackPoint, error) {
	content, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var document struct {
		Points []trackPoint `xml:"trk>trkseg>trkpt"`
	}
	if err := xml.Unmarshal(content, &document); err != nil {
		return nil, err
	}
	for i := range document.Points {
		at, err := time.Parse(time.RFC3339, strings.TrimSpace(document.Points[i].Time))
		if err != nil {
			return nil, err
		}
		document.Points[i].at = at.UTC()
	}
	return document.Points, nil
}

// splitByUTCDay は全ファイルの点を UTC の日付で分ける。1日の中は時刻順にし、同じ時刻の点は1つにする。
func splitByUTCDay(files []gpxFile) map[string][]trackPoint {
	days := map[string][]trackPoint{}
	for _, file := range files {
		for _, point := range file.points {
			day := point.at.Format(dayFormat)
			days[day] = append(days[day], point)
		}
	}
	for day, points := range days {
		slices.SortStableFunc(points, func(a, b trackPoint) int { return cmp.Compare(a.at.UnixNano(), b.at.UnixNano()) })
		days[day] = slices.CompactFunc(points, func(a, b trackPoint) bool { return a.at.Equal(b.at) })
	}
	return days
}

// renderGPX は1日分の GPX を組み立てる。同じ点からは毎回同じ中身になる（中身が変わったかをハッシュで見るため）。
func renderGPX(day string, points []trackPoint) []byte {
	var out bytes.Buffer
	out.WriteString(`<?xml version="1.0" encoding="UTF-8"?>` + "\n")
	fmt.Fprintf(&out, `<gpx version="1.0" creator="%s" xmlns="http://www.topografix.com/GPX/1/0">`, gkillclient.AppName)
	fmt.Fprintf(&out, "<trk><name>%s</name><trkseg>\n", day)
	for _, point := range points {
		out.WriteString(`<trkpt lat="`)
		_ = xml.EscapeText(&out, []byte(point.Latitude))
		out.WriteString(`" lon="`)
		_ = xml.EscapeText(&out, []byte(point.Longitude))
		out.WriteString(`">`)
		if point.Elevation != "" {
			out.WriteString("<ele>")
			_ = xml.EscapeText(&out, []byte(point.Elevation))
			out.WriteString("</ele>")
		}
		fmt.Fprintf(&out, "<time>%s</time></trkpt>\n", point.at.Format("2006-01-02T15:04:05.000Z"))
	}
	out.WriteString("</trkseg></trk></gpx>\n")
	return out.Bytes()
}
