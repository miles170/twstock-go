package twstock

import (
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"reflect"
	"strings"

	"github.com/PuerkitoBio/goquery"
	"github.com/google/go-querystring/query"
	"golang.org/x/text/encoding/traditionalchinese"
	"golang.org/x/text/transform"
)

const (
	Version = "1.1.6"

	defaultTwseBaseURL     = "https://www.twse.com.tw"
	defaultTpexBaseURL     = "https://www.tpex.org.tw"
	defaultMisTwseBaseURL  = "https://mis.twse.com.tw/"
	defaultIsinTwseBaseURL = "https://isin.twse.com.tw"
	defaultTaifexBaseURL   = "https://www.taifex.com.tw"
)

// A Client manages communication with the API.
type Client struct {
	// HTTP client used to communicate with the API.
	client *http.Client

	twseBaseURL *url.URL
	twseDecoder transform.Transformer

	tpexBaseURL *url.URL

	misTwseBaseURL *url.URL

	isinTwseBaseURL *url.URL
	isinTwseDecoder transform.Transformer

	taifexBaseURL *url.URL

	// Services used for talking to different parts of the API.
	MarketData *MarketDataService
	Security   *SecurityService
	Quote      *QuoteService
}

func mustParseURL(rawURL string) *url.URL {
	u, err := url.Parse(rawURL)
	if err != nil {
		panic(err)
	}
	return u
}

// addOptions adds the parameters in opts as URL query parameters to s. opts
// must be a struct whose fields may contain "url" tags.
func addOptions(u *url.URL, opts any) (*url.URL, error) {
	v := reflect.ValueOf(opts)
	if v.Kind() == reflect.Pointer && v.IsNil() {
		return u, nil
	}

	qs, err := query.Values(opts)
	if err != nil {
		return nil, err
	}

	u.RawQuery = qs.Encode()
	return u, nil
}

// NewClient returns a new twstock API client.
func NewClient() *Client {
	httpClient := &http.Client{Transport: newTransport()}
	c := &Client{
		client: httpClient,

		twseBaseURL: mustParseURL(defaultTwseBaseURL),
		twseDecoder: transform.Nop,

		tpexBaseURL: mustParseURL(defaultTpexBaseURL),

		misTwseBaseURL: mustParseURL(defaultMisTwseBaseURL),

		isinTwseBaseURL: mustParseURL(defaultIsinTwseBaseURL),
		isinTwseDecoder: traditionalchinese.Big5.NewDecoder(),

		taifexBaseURL: mustParseURL(defaultTaifexBaseURL),
	}
	c.MarketData = &MarketDataService{client: c}
	c.Security = &SecurityService{client: c}
	c.Quote = &QuoteService{client: c}
	return c
}

func newTransport() *http.Transport {
	rootCAs, err := x509.SystemCertPool()
	if err != nil {
		panic(fmt.Sprintf("load system certificate pool: %v", err))
	}
	if !rootCAs.AppendCertsFromPEM([]byte(tpexIntermediateCertificate)) {
		panic("load TPEx intermediate certificate")
	}

	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.TLSClientConfig = &tls.Config{
		MinVersion: tls.VersionTLS12,
		RootCAs:    rootCAs,
	}
	return transport
}

// NewRequest creates an API request.
func (c *Client) NewRequest(method, urlStr string, body any) (*http.Request, error) {
	var buf io.Reader
	contentType := ""

	if v, ok := body.(string); ok {
		buf = strings.NewReader(v)
		contentType = "application/x-www-form-urlencoded"
	}

	req, err := http.NewRequest(method, urlStr, buf)
	if err != nil {
		return nil, err
	}

	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}

	return req, nil
}

// Do sends an API request and returns the API response.
func (c *Client) Do(req *http.Request, v any) (*http.Response, error) {
	resp, err := c.client.Do(req) //nolint:gosec
	if err != nil {
		return nil, err
	}

	defer resp.Body.Close()

	if err := CheckResponse(resp); err != nil {
		return resp, err
	}

	if v != nil {
		if err := json.NewDecoder(resp.Body).Decode(v); err != nil {
			return resp, err
		}
	}
	return resp, nil
}

// DoTransformToDocument sends an API request and returns the goquery.Document.
func (c *Client) DoTransformToDocument(req *http.Request, t transform.Transformer) (*goquery.Document, error) {
	resp, err := c.client.Do(req) //nolint:gosec
	if err != nil {
		return nil, err
	}

	defer resp.Body.Close()

	if err := CheckResponse(resp); err != nil {
		return nil, err
	}

	body := transform.NewReader(resp.Body, t)
	doc, err := goquery.NewDocumentFromReader(body)
	if err != nil {
		return nil, err
	}
	return doc, nil
}

type ErrorResponse struct {
	Response *http.Response // HTTP response that caused this error
}

func (r *ErrorResponse) Error() string {
	return fmt.Sprintf("%v %v: %d",
		r.Response.Request.Method, r.Response.Request.URL,
		r.Response.StatusCode)
}

// CheckResponse checks the API response for errors
func CheckResponse(r *http.Response) error {
	if c := r.StatusCode; 200 <= c && c <= 299 {
		return nil
	}
	errorResponse := &ErrorResponse{Response: r}
	return errorResponse
}
