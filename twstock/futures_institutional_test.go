package twstock

import (
	"errors"
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/golang-sql/civil"
	"github.com/google/go-cmp/cmp"
)

const sampleTaifexInstitutionalCSV = "\xef\xbb\xbfDate,Contract Code,Item,Trading Volume (Long),Trading Value (Long)(Thousands),Trading Volume (Short),Trading Value (Short)(Thousands),Trading Volume (Net),Trading Value (Net)(Thousands),Open Interest (Long),Contract Value of Open Interest (Long)(Thousands),Open Interest (Short),Contract Value of Open Interest (Short)(Thousands),Open Interest (Net),Contract Value of Open Interest (Net)(Thousands)\r\n" +
	"2026/12/23,TX,Dealers,6110,46236636,4785,36186580,1325,10050057,2354,17607741,4437,33176410,-2083,-15568669\r\n" +
	"2026/12/23,TX,Investment Trust Companies,380,2838603,4269,31919714,-3889,-29081111,100258,749207982,3893,29091610,96365,720116372\r\n" +
	"2026/12/23,TX,FINI,64460,490476222,57522,437861896,6938,52614326,6379,47672460,104982,784551621,-98603,-736879161\r\n" +
	"2026/12/23,MTX,FINI,100,1000,150,1500,-50,-500,1200,12000,800,8000,400,4000\r\n"

func TestMarketDataService_DownloadFuturesInstitutionalPositions(t *testing.T) {
	client, mux, teardown := setup()
	t.Cleanup(teardown)

	start := civil.Date{Year: 2026, Month: time.December, Day: 22}
	end := civil.Date{Year: 2026, Month: time.December, Day: 23}

	mux.HandleFunc("POST /enl/eng3/futContractsDateDown", func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseForm(); err != nil {
			t.Fatalf("ParseForm: %v", err)
		}
		if got := r.FormValue("queryStartDate"); got != "2026/12/22" {
			t.Errorf("queryStartDate = %q, want 2026/12/22", got)
		}
		if got := r.FormValue("queryEndDate"); got != "2026/12/23" {
			t.Errorf("queryEndDate = %q, want 2026/12/23", got)
		}
		if got := r.FormValue("commodityId"); got != "" {
			t.Errorf("commodityId = %q, want empty", got)
		}
		_, _ = fmt.Fprint(w, sampleTaifexInstitutionalCSV)
	})

	got, err := client.MarketData.DownloadFuturesInstitutionalPositions(start, end, "")
	if err != nil {
		t.Fatal(err)
	}
	want := []FuturesInstitutionalPosition{
		{
			Date:                  civil.Date{Year: 2026, Month: time.December, Day: 23},
			Contract:              "TX",
			Institution:           InstitutionDealer,
			TradingLongLots:       6110,
			TradingShortLots:      4785,
			TradingNetLots:        1325,
			OpenInterestLongLots:  2354,
			OpenInterestShortLots: 4437,
			OpenInterestNetLots:   -2083,
		},
		{
			Date:                  civil.Date{Year: 2026, Month: time.December, Day: 23},
			Contract:              "TX",
			Institution:           InstitutionTrust,
			TradingLongLots:       380,
			TradingShortLots:      4269,
			TradingNetLots:        -3889,
			OpenInterestLongLots:  100258,
			OpenInterestShortLots: 3893,
			OpenInterestNetLots:   96365,
		},
		{
			Date:                  civil.Date{Year: 2026, Month: time.December, Day: 23},
			Contract:              "TX",
			Institution:           InstitutionForeign,
			TradingLongLots:       64460,
			TradingShortLots:      57522,
			TradingNetLots:        6938,
			OpenInterestLongLots:  6379,
			OpenInterestShortLots: 104982,
			OpenInterestNetLots:   -98603,
		},
		{
			Date:                  civil.Date{Year: 2026, Month: time.December, Day: 23},
			Contract:              "MTX",
			Institution:           InstitutionForeign,
			TradingLongLots:       100,
			TradingShortLots:      150,
			TradingNetLots:        -50,
			OpenInterestLongLots:  1200,
			OpenInterestShortLots: 800,
			OpenInterestNetLots:   400,
		},
	}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("result mismatch (-want +got):\n%s", diff)
	}
}

func TestMarketDataService_DownloadFuturesInstitutionalPositionsInvalidInput(t *testing.T) {
	for _, tc := range []struct {
		name  string
		start civil.Date
		end   civil.Date
	}{
		{"zero start", civil.Date{}, civil.Date{Year: 2026, Month: time.December, Day: 23}},
		{"invalid day", civil.Date{Year: 2026, Month: time.February, Day: 30}, civil.Date{Year: 2026, Month: time.March, Day: 1}},
		{"end before start", civil.Date{Year: 2026, Month: time.December, Day: 24}, civil.Date{Year: 2026, Month: time.December, Day: 23}},
		{"span over 365 days", civil.Date{Year: 2025, Month: time.January, Day: 1}, civil.Date{Year: 2026, Month: time.January, Day: 2}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client, mux, teardown := setup()
			t.Cleanup(teardown)
			mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
				t.Error("invalid input issued HTTP request")
			})
			got, err := client.MarketData.DownloadFuturesInstitutionalPositions(tc.start, tc.end, "TXF")
			if err == nil || got != nil {
				t.Fatalf("got %v, %v; want nil result and error", got, err)
			}
		})
	}
}

func TestMarketDataService_DownloadFuturesInstitutionalPositionsFailures(t *testing.T) {
	header := "Date,Contract Code,Item,Trading Volume (Long),Trading Value (Long)(Thousands),Trading Volume (Short),Trading Value (Short)(Thousands),Trading Volume (Net),Trading Value (Net)(Thousands),Open Interest (Long),Contract Value of Open Interest (Long)(Thousands),Open Interest (Short),Contract Value of Open Interest (Short)(Thousands),Open Interest (Net),Contract Value of Open Interest (Net)(Thousands)\n"
	for _, tc := range []struct {
		name    string
		status  int
		body    string
		wantErr error
	}{
		{"HTTP failure", http.StatusServiceUnavailable, "", nil},
		{"empty body", http.StatusOK, "   \n", ErrNoData},
		{"HTML no data", http.StatusOK, `<html><script>alert("No Data");</script></html>`, ErrNoData},
		{"HTML date out of range", http.StatusOK, `<html><script>alert("日期時間錯誤 DateTime error");</script></html>`, ErrDateOutOffRange},
		{"unexpected HTML", http.StatusOK, `<html><body>maintenance</body></html>`, nil},
		{"header only", http.StatusOK, header, ErrNoData},
		{"bad header", http.StatusOK, "foo,bar,baz\n1,2,3\n", nil},
		{"short row", http.StatusOK, header + "2026/12/23,TX,FINI,1,2\n", nil},
		{"unknown institution", http.StatusOK, header + "2026/12/23,TX,Retail,1,2,3,4,5,6,7,8,9,10,11,12\n", nil},
		{"invalid date", http.StatusOK, header + "2026/99/99,TX,FINI,1,2,3,4,5,6,7,8,9,10,11,12\n", nil},
		{"invalid integer", http.StatusOK, header + "2026/12/23,TX,FINI,1,2,3,4,5,6,bad,8,9,10,11,12\n", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client, mux, teardown := setup()
			t.Cleanup(teardown)
			mux.HandleFunc("POST /enl/eng3/futContractsDateDown", func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(tc.status)
				_, _ = fmt.Fprint(w, tc.body)
			})
			got, err := client.MarketData.DownloadFuturesInstitutionalPositions(
				civil.Date{Year: 2026, Month: time.December, Day: 22},
				civil.Date{Year: 2026, Month: time.December, Day: 23},
				"TXF",
			)
			if err == nil || got != nil {
				t.Fatalf("got %v, %v; want nil result and error", got, err)
			}
			if tc.wantErr != nil && !errors.Is(err, tc.wantErr) {
				t.Errorf("got %v, want %v", err, tc.wantErr)
			}
			if tc.status != http.StatusOK {
				if httpErr, ok := errors.AsType[*ErrorResponse](err); !ok || httpErr.Response.StatusCode != tc.status {
					t.Errorf("got %v, want HTTP status %d", err, tc.status)
				}
			}
		})
	}
}

func TestMarketDataService_DownloadFuturesInstitutionalPositionsTransportFailure(t *testing.T) {
	client, _, teardown := setup()
	teardown()
	got, err := client.MarketData.DownloadFuturesInstitutionalPositions(
		civil.Date{Year: 2026, Month: time.December, Day: 22},
		civil.Date{Year: 2026, Month: time.December, Day: 23},
		"",
	)
	if err == nil || got != nil {
		t.Fatalf("got %v, %v; want nil result and transport error", got, err)
	}
}
