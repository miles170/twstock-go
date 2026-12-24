package twstock

import (
	"bytes"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/golang-sql/civil"
)

const (
	taifexFuturesInstitutionalPath = "/enl/eng3/futContractsDateDown"
	maxTaifexQuerySpanDays         = 365
)

// FuturesInstitution identifies an institutional investor group in TAIFEX reports.
type FuturesInstitution string

const (
	InstitutionDealer  FuturesInstitution = "dealer"
	InstitutionTrust   FuturesInstitution = "trust"
	InstitutionForeign FuturesInstitution = "foreign"
)

// FuturesInstitutionalPosition contains daily TAIFEX institutional futures trading
// and open interest lot counts for one contract and investor group.
type FuturesInstitutionalPosition struct {
	Date                  civil.Date
	Contract              string
	Institution           FuturesInstitution
	TradingLongLots       int
	TradingShortLots      int
	TradingNetLots        int
	OpenInterestLongLots  int
	OpenInterestShortLots int
	OpenInterestNetLots   int
}

func parseTaifexInstitution(raw string) (FuturesInstitution, error) {
	switch strings.TrimSpace(raw) {
	case "Dealers":
		return InstitutionDealer, nil
	case "Investment Trust Companies":
		return InstitutionTrust, nil
	case "FINI":
		return InstitutionForeign, nil
	default:
		return "", fmt.Errorf("unknown TAIFEX institution: %q", raw)
	}
}

func parseTaifexDate(raw string) (civil.Date, error) {
	t, err := time.Parse("2006/01/02", strings.TrimSpace(raw))
	if err != nil {
		return civil.Date{}, fmt.Errorf("failed parsing TAIFEX date %q: %w", raw, err)
	}
	return civil.DateOf(t), nil
}

func parseTaifexInt(raw string) (int, error) {
	cleaned := strings.ReplaceAll(strings.TrimSpace(raw), ",", "")
	v, err := strconv.Atoi(cleaned)
	if err != nil {
		return 0, fmt.Errorf("failed parsing TAIFEX integer %q: %w", raw, err)
	}
	return v, nil
}

// DownloadFuturesInstitutionalPositions downloads daily TAIFEX institutional
// futures trading and open interest positions for [start, end] (inclusive, at
// most 366 calendar days). Pass contract == "" to download all contracts, or a
// TAIFEX commodityId such as "TXF", "MXF", or "TMF" to filter upstream.
func (s *MarketDataService) DownloadFuturesInstitutionalPositions(start, end civil.Date, contract string) ([]FuturesInstitutionalPosition, error) {
	if !start.IsValid() || !end.IsValid() || end.Before(start) {
		return nil, fmt.Errorf("invalid TAIFEX date range: %s to %s", start, end)
	}
	if end.DaysSince(start) > maxTaifexQuerySpanDays {
		return nil, fmt.Errorf("TAIFEX date range %s to %s exceeds %d days", start, end, maxTaifexQuerySpanDays)
	}

	u, err := s.client.taifexBaseURL.Parse(taifexFuturesInstitutionalPath)
	if err != nil {
		return nil, err
	}
	form := url.Values{
		"queryStartDate": {fmt.Sprintf("%04d/%02d/%02d", start.Year, start.Month, start.Day)},
		"queryEndDate":   {fmt.Sprintf("%04d/%02d/%02d", end.Year, end.Month, end.Day)},
		"commodityId":    {strings.TrimSpace(contract)},
	}
	req, err := s.client.NewRequest(http.MethodPost, u.String(), form.Encode())
	if err != nil {
		return nil, err
	}
	resp, err := s.client.client.Do(req) //nolint:gosec
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if err := CheckResponse(resp); err != nil {
		return nil, err
	}

	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}
	trimmed := bytes.TrimSpace(bytes.TrimPrefix(raw, []byte("\xef\xbb\xbf")))
	if len(trimmed) == 0 {
		return nil, ErrNoData
	}
	if trimmed[0] == '<' {
		text := string(trimmed)
		if strings.Contains(text, "No Data") {
			return nil, ErrNoData
		}
		if strings.Contains(text, "DateTime error") || strings.Contains(text, "日期時間錯誤") {
			return nil, ErrDateOutOffRange
		}
		return nil, fmt.Errorf("unexpected TAIFEX HTML response")
	}

	reader := csv.NewReader(bytes.NewReader(trimmed))
	reader.FieldsPerRecord = -1

	header, err := reader.Read()
	if err != nil {
		return nil, fmt.Errorf("read TAIFEX CSV header: %w", err)
	}
	if len(header) < 15 || strings.TrimSpace(header[0]) != "Date" || strings.TrimSpace(header[1]) != "Contract Code" || strings.TrimSpace(header[2]) != "Item" {
		return nil, fmt.Errorf("unexpected TAIFEX CSV header: %v", header)
	}

	var result []FuturesInstitutionalPosition
	for {
		rec, err := reader.Read()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("read TAIFEX CSV row: %w", err)
		}
		if len(rec) == 0 || (len(rec) == 1 && strings.TrimSpace(rec[0]) == "") {
			continue
		}
		if len(rec) < 15 {
			return nil, fmt.Errorf("short TAIFEX CSV row (%d columns): %v", len(rec), rec)
		}
		date, err := parseTaifexDate(rec[0])
		if err != nil {
			return nil, err
		}
		code := strings.TrimSpace(rec[1])
		if code == "" {
			return nil, fmt.Errorf("missing contract code on %s", date)
		}
		inst, err := parseTaifexInstitution(rec[2])
		if err != nil {
			return nil, err
		}
		tradingLong, err := parseTaifexInt(rec[3])
		if err != nil {
			return nil, err
		}
		tradingShort, err := parseTaifexInt(rec[5])
		if err != nil {
			return nil, err
		}
		tradingNet, err := parseTaifexInt(rec[7])
		if err != nil {
			return nil, err
		}
		oiLong, err := parseTaifexInt(rec[9])
		if err != nil {
			return nil, err
		}
		oiShort, err := parseTaifexInt(rec[11])
		if err != nil {
			return nil, err
		}
		oiNet, err := parseTaifexInt(rec[13])
		if err != nil {
			return nil, err
		}
		result = append(result, FuturesInstitutionalPosition{
			Date:                  date,
			Contract:              code,
			Institution:           inst,
			TradingLongLots:       tradingLong,
			TradingShortLots:      tradingShort,
			TradingNetLots:        tradingNet,
			OpenInterestLongLots:  oiLong,
			OpenInterestShortLots: oiShort,
			OpenInterestNetLots:   oiNet,
		})
	}
	if len(result) == 0 {
		return nil, ErrNoData
	}
	return result, nil
}
