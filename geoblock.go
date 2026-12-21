// Package geoblock a Traefik plugin to block requests based on their country of origin.
package geoblock

import (
	"context"
	"encoding/gob"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"regexp"
	"strings"
	"sync"
	"time"

	lru "github.com/PascalMinder/geoblock/lrucache"
)

const (
	xForwardedFor                      = "X-Forwarded-For"
	xRealIP                            = "X-Real-IP"
	countryHeader                      = "X-IPCountry"
	defaultCacheTTL                    = 30 * 24 * time.Hour // legacy forceMonthlyUpdate interval
	unknownCountryCode                 = "AA"
	countryCodeLength                  = 2
	defaultDeniedRequestHTTPStatusCode = 403
	defaultCacheWriteCycle             = 15
	// maxRequestIPCount caps how many IPs from X-Forwarded-For and X-Real-IP
	// are evaluated per request.
	maxRequestIPCount = 10
	// failureCacheTTL is how long a failed lookup is remembered. Within this
	// window requests from the same IP replay the configured allow/deny policy.
	failureCacheTTL = 30 * time.Second
	// maxAPIResponseBytes bounds how much of an API response is read. A valid
	// response is a two-letter country code (or a short unknown sentinel), so
	// anything larger is invalid and must not be buffered.
	maxAPIResponseBytes = 64
	// maxJSONAPIResponseBytes bounds a JSON response when apiCountryField is
	// set. JSON APIs answer with more fields than the country code.
	maxJSONAPIResponseBytes = 4096
	// apiMaxIdleConnsPerHost sizes the keep-alive connection pool towards the
	// geolocation API. This allows to avoid a fresh TLS handshake for most
	// calls.
	apiMaxIdleConnsPerHost = 16
)

// Kinds of lookup failure recorded in negatively cached entries. The timeout
// kind is kept separate because ignoreApiTimeout applies only to timeouts.
const (
	failureNone = iota
	failureGeneric
	failureTimeout
)

// Config the plugin configuration.
type Config struct {
	SilentStartUp                bool     `yaml:"silentStartUp"`
	AllowLocalRequests           bool     `yaml:"allowLocalRequests"`
	LogLocalRequests             bool     `yaml:"logLocalRequests"`
	LogAllowedRequests           bool     `yaml:"logAllowedRequests"`
	LogAPIRequests               bool     `yaml:"logApiRequests"`
	API                          string   `yaml:"api"`
	APICountryField              string   `yaml:"apiCountryField"`
	APITimeoutMs                 int      `yaml:"apiTimeoutMs"`
	IgnoreAPITimeout             bool     `yaml:"ignoreApiTimeout"`
	IgnoreAPIFailures            bool     `yaml:"ignoreApiFailures"`
	IPGeolocationHTTPHeaderField string   `yaml:"ipGeolocationHttpHeaderField"`
	XForwardedForReverseProxy    bool     `yaml:"xForwardedForReverseProxy"`
	CacheSize                    int      `yaml:"cacheSize"`
	CacheTTLSeconds              int      `yaml:"cacheTtlSeconds"`
	ForceMonthlyUpdate           bool     `yaml:"forceMonthlyUpdate"`
	AllowUnknownCountries        bool     `yaml:"allowUnknownCountries"`
	UnknownCountryAPIResponse    string   `yaml:"unknownCountryApiResponse"`
	BlackListMode                bool     `yaml:"blacklist"`
	Countries                    []string `yaml:"countries,omitempty"`
	AllowedIPAddresses           []string `yaml:"allowedIPAddresses,omitempty"`
	AddCountryHeader             bool     `yaml:"addCountryHeader"`
	HTTPStatusCodeDeniedRequest  int      `yaml:"httpStatusCodeDeniedRequest"`
	RedirectURLIfDenied          string   `yaml:"redirectUrlIfDenied"`
	ExcludedPathPatterns         []string `yaml:"excludedPathPatterns,omitempty"`
	LogFilePath                  string   `yaml:"logFilePath"`
	IPDatabaseCachePath          string   `yaml:"ipDatabaseCachePath"`
}

type ipEntry struct {
	Country   string
	Timestamp time.Time
	// Failure marks a negatively cached lookup. Zero means a successful lookup.
	Failure int
}

// Not a String method: under Yaegi, methods make ipEntry unencodable by gob.
func formatIPEntry(e ipEntry) string {
	switch e.Failure {
	case failureTimeout:
		return fmt.Sprintf("{lookup timeout %s}", e.Timestamp)
	case failureGeneric:
		return fmt.Sprintf("{lookup failure %s}", e.Timestamp)
	default:
		return fmt.Sprintf("{%s %s}", e.Country, e.Timestamp)
	}
}

// CreateConfig creates the default plugin configuration.
func CreateConfig() *Config {
	return &Config{}
}

// GeoBlock a Traefik plugin.
type GeoBlock struct {
	next                         http.Handler
	lookups                      *lookupGroup
	silentStartUp                bool
	allowLocalRequests           bool
	logLocalRequests             bool
	logAllowedRequests           bool
	logAPIRequests               bool
	apiURI                       string
	apiCountryField              string
	apiClient                    *http.Client
	cacheTTL                     time.Duration
	ignoreAPITimeout             bool
	ignoreAPIFailures            bool
	iPGeolocationHTTPHeaderField string
	xForwardedForReverseProxy    bool
	forceMonthlyUpdate           bool
	allowUnknownCountries        bool
	unknownCountryCode           string
	blackListMode                bool
	countries                    []string
	allowedIPAddresses           []net.IP
	allowedIPRanges              []*net.IPNet
	privateIPRanges              []*net.IPNet
	addCountryHeader             bool
	httpStatusCodeDeniedRequest  int
	database                     *lru.LRUCache
	logFile                      *os.File
	redirectURLIfDenied          string
	excludedPathRegexps          []*regexp.Regexp
	name                         string
	infoLogger                   *log.Logger
	ipDatabasePersistence        *CachePersist
}

// New created a new GeoBlock plugin.
func New(ctx context.Context, next http.Handler, config *Config, name string) (http.Handler, error) {
	gob.Register(ipEntry{})
	infoLogger := buildLogger()

	if err := validateConfig(config); err != nil {
		return nil, err
	}

	if err := applyDefaults(config); err != nil {
		return nil, err
	}

	allowedIPAddresses, allowedIPRanges, err := parseAllowedIPAddresses(config.AllowedIPAddresses)
	if err != nil {
		return nil, err
	}

	excludedPathRegexps, err := compileExcludedPathPatterns(config.ExcludedPathPatterns)
	if err != nil {
		return nil, err
	}

	infoLogger.SetOutput(os.Stdout)
	if !config.SilentStartUp {
		infoLogger.Printf("%s: Starting middleware", name)
		printConfiguration(name, config, infoLogger)
	}

	logFile, err := buildLogTarget(ctx, config, infoLogger, name)
	if err != nil {
		return nil, err
	}

	cache, ipDB, err := buildCache(config, infoLogger, name)
	if err != nil {
		return nil, err
	}

	return buildGeoBlock(
		next, config, name, infoLogger, logFile, cache, ipDB,
		allowedIPAddresses, allowedIPRanges, excludedPathRegexps,
	), nil
}

func validateConfig(config *Config) error {
	if len(config.API) == 0 || !strings.Contains(config.API, "{ip}") {
		return fmt.Errorf("no api uri given")
	}

	if len(config.Countries) == 0 {
		return fmt.Errorf("no allowed country code provided")
	}

	return nil
}

func applyDefaults(config *Config) error {
	if config.APITimeoutMs == 0 {
		config.APITimeoutMs = 750
	}

	deniedRequestHTTPStatusCode, err := getHTTPStatusCodeDeniedRequest(config.HTTPStatusCodeDeniedRequest)
	if err != nil {
		return err
	}
	config.HTTPStatusCodeDeniedRequest = deniedRequestHTTPStatusCode

	return nil
}

func buildLogger() *log.Logger {
	return log.New(io.Discard, "INFO: GeoBlock: ", log.Ldate|log.Ltime)
}

func buildLogTarget(ctx context.Context, config *Config, logger *log.Logger, name string) (*os.File, error) {
	if len(config.LogFilePath) == 0 {
		return nil, nil
	}

	logTarget, err := CreateCustomLogTarget(ctx, logger, name, config.LogFilePath)
	if err != nil {
		return nil, err
	}

	return logTarget, nil
}

func buildCache(config *Config, logger *log.Logger, name string) (*lru.LRUCache, *CachePersist, error) {
	cacheOptions := Options{
		CacheSize:       config.CacheSize,
		CachePath:       config.IPDatabaseCachePath,
		PersistInterval: defaultCacheWriteCycle,
		Logger:          logger,
		SilentStartUp:   config.SilentStartUp,
		Name:            name,
	}

	// Share one cache + persistence worker per middleware (see GetOrInitCache).
	return GetOrInitCache(cacheOptions)
}

func buildGeoBlock(
	next http.Handler,
	config *Config,
	name string,
	logger *log.Logger,
	logFile *os.File,
	cache *lru.LRUCache,
	ipDB *CachePersist,
	allowedIPAddresses []net.IP,
	allowedIPRanges []*net.IPNet,
	excludedPathRegexps []*regexp.Regexp,
) *GeoBlock {
	return &GeoBlock{
		next:                         next,
		silentStartUp:                config.SilentStartUp,
		allowLocalRequests:           config.AllowLocalRequests,
		logLocalRequests:             config.LogLocalRequests,
		logAllowedRequests:           config.LogAllowedRequests,
		logAPIRequests:               config.LogAPIRequests,
		apiURI:                       config.API,
		apiCountryField:              config.APICountryField,
		apiClient:                    newAPIClient(config.APITimeoutMs),
		cacheTTL:                     time.Duration(config.CacheTTLSeconds) * time.Second,
		ignoreAPITimeout:             config.IgnoreAPITimeout,
		ignoreAPIFailures:            config.IgnoreAPIFailures,
		iPGeolocationHTTPHeaderField: config.IPGeolocationHTTPHeaderField,
		xForwardedForReverseProxy:    config.XForwardedForReverseProxy,
		forceMonthlyUpdate:           config.ForceMonthlyUpdate,
		allowUnknownCountries:        config.AllowUnknownCountries,
		unknownCountryCode:           config.UnknownCountryAPIResponse,
		blackListMode:                config.BlackListMode,
		countries:                    config.Countries,
		allowedIPAddresses:           allowedIPAddresses,
		allowedIPRanges:              allowedIPRanges,
		privateIPRanges:              initPrivateIPBlocks(),
		database:                     cache,
		addCountryHeader:             config.AddCountryHeader,
		httpStatusCodeDeniedRequest:  config.HTTPStatusCodeDeniedRequest,
		logFile:                      logFile,
		redirectURLIfDenied:          config.RedirectURLIfDenied,
		excludedPathRegexps:          excludedPathRegexps,
		name:                         name,
		infoLogger:                   logger,
		ipDatabasePersistence:        ipDB, // may be nil => feature OFF
		lookups:                      &lookupGroup{calls: make(map[string]*lookupCall)},
	}
}

func (a *GeoBlock) ServeHTTP(rw http.ResponseWriter, req *http.Request) {
	fullURL := req.Host + req.URL.Path
	if a.isPathExcluded(fullURL) {
		if a.logAllowedRequests {
			a.infoLogger.Printf("%s: request allowed for [%s] due to excluded path pattern", a.name, fullURL)
		}
		a.next.ServeHTTP(rw, req)
		return
	}

	requestIPAddresses, err := a.collectRemoteIP(req)
	if err != nil {
		// if one of the ip addresses could not be parsed, return status forbidden
		a.infoLogger.Printf("%s: %s", a.name, err)
		rw.WriteHeader(http.StatusForbidden)
		return
	}

	if a.logAllowedRequests {
		a.infoLogger.Printf("%s: evaluating client IP(s) [%s] for [%s]", a.name, formatIPList(requestIPAddresses), fullURL)
	}

	// Only keep the first IP address (should be the client, if the proxy behaves itself)
	// so we can check whether it is allowed or denied.
	if a.xForwardedForReverseProxy {
		if len(requestIPAddresses) == 0 {
			a.infoLogger.Printf("%s: no client IP found in request headers", a.name)
			rw.WriteHeader(http.StatusForbidden)
			return
		}
		requestIPAddresses = requestIPAddresses[:1]
	}

	for _, requestIPAddress := range requestIPAddresses {
		if !a.allowDenyIPAddress(requestIPAddress, req) {
			if len(a.redirectURLIfDenied) != 0 {
				rw.Header().Set("Location", a.redirectURLIfDenied)
				rw.WriteHeader(http.StatusFound)
				return
			}

			rw.WriteHeader(a.httpStatusCodeDeniedRequest)
			return
		}
	}

	a.next.ServeHTTP(rw, req)
}

func (a *GeoBlock) isPathExcluded(path string) bool {
	for _, pattern := range a.excludedPathRegexps {
		if pattern.MatchString(path) {
			return true
		}
	}
	return false
}

func (a *GeoBlock) allowDenyIPAddress(requestIPAddr *net.IP, req *http.Request) bool {
	// check if the request IP address is explicitly allowed
	if ipInSlice(*requestIPAddr, a.allowedIPAddresses) {
		if a.addCountryHeader {
			ok, countryCode := a.cachedRequestIP(requestIPAddr, req)
			if ok && len(countryCode) > 0 {
				req.Header.Set(countryHeader, countryCode)
			}
		}
		if a.logAllowedRequests {
			a.infoLogger.Printf("%s: request allowed [%s] since the IP address is explicitly allowed", a.name, requestIPAddr)
		}
		return true
	}

	// check if the request IP address is contained within one of the explicitly allowed IP address ranges
	for _, ipRange := range a.allowedIPRanges {
		if ipRange.Contains(*requestIPAddr) {
			if a.addCountryHeader {
				ok, countryCode := a.cachedRequestIP(requestIPAddr, req)
				if ok && len(countryCode) > 0 {
					req.Header.Set(countryHeader, countryCode)
				}
			}
			if a.logAllowedRequests {
				a.infoLogger.Printf("%s: request allowed [%s] since the IP address is explicitly allowed", a.name, requestIPAddr)
			}
			return true
		}
	}

	// check if the request IP address is a local address and if those are allowed
	if isPrivateIP(*requestIPAddr, a.privateIPRanges) {
		if a.allowLocalRequests {
			if a.logLocalRequests {
				a.infoLogger.Printf("%s: request allowed [%s] since local IP addresses are allowed", a.name, requestIPAddr)
			}
			return true
		}

		// Always surface local denials: this is the most common cause of an
		// unexplained 403 (the evaluated IP is a proxy/private address), so the
		// reason must be visible even when logLocalRequests is off.
		a.infoLogger.Printf("%s: request denied [%s] since local IP addresses are denied", a.name, requestIPAddr)
		return false
	}

	// check if the GeoIP database contains an entry for the request IP address
	allowed, countryCode := a.allowDenyCachedRequestIP(requestIPAddr, req)

	if a.addCountryHeader && len(countryCode) > 0 {
		req.Header.Set(countryHeader, countryCode)
	}

	return allowed
}

// shouldRefreshEntry reports whether a cached entry has outlived its TTL and
// must be re-fetched from the API.
//
// Negatively cached failures always expire after failureCacheTTL so the API is
// retried soon after an outage. For successful lookups an explicit
// cacheTtlSeconds takes effect on its own. When it is unset (<= 0),
// forceMonthlyUpdate preserves the legacy behavior of refreshing entries once
// they are ~30 days old otherwise entries never expire by age.
func (a *GeoBlock) shouldRefreshEntry(entry ipEntry) bool {
	if entry.Failure != failureNone {
		return time.Since(entry.Timestamp) >= failureCacheTTL
	}

	ttl := a.cacheTTL
	if ttl <= 0 {
		if !a.forceMonthlyUpdate {
			return false
		}
		ttl = defaultCacheTTL
	}

	return time.Since(entry.Timestamp) >= ttl
}

func (a *GeoBlock) allowDenyCachedRequestIP(requestIPAddr *net.IP, req *http.Request) (bool, string) {
	ipAddressString := requestIPAddr.String()
	cacheEntry, cacheHit := a.database.Get(ipAddressString)

	var entry ipEntry
	var err error
	if !cacheHit {
		entry, err = a.createNewIPEntry(req, ipAddressString)
		if err != nil {
			return a.handleLookupError(err, requestIPAddr), ""
		}
	} else {
		entry = cacheEntry.(ipEntry)
		// order has changed
		a.ipDatabasePersistence.MarkDirty()
	}

	if a.logAPIRequests {
		a.infoLogger.Printf("%s: [%s] loaded from database: %s", a.name, requestIPAddr, formatIPEntry(entry))
	}

	// check if existing entry is older than the configured cache TTL, if so update the entry
	if a.shouldRefreshEntry(entry) {
		entry, err = a.createNewIPEntry(req, ipAddressString)
		if err != nil {
			return a.handleLookupError(err, requestIPAddr), ""
		}
	}

	// a cached failure that has not expired yet. Replay the
	// allow/deny policy without a new API round trip.
	if entry.Failure != failureNone {
		return a.handleCachedLookupFailure(entry, requestIPAddr), ""
	}

	// check if we are in black/white-list mode and allow/deny based on country code.
	// Note: allowUnknownCountries only has an effect in whitelist mode. In blacklist
	// mode an unknown country is, by definition, not on the blocklist, so
	// isCountryAllowed is already true and the allowUnknownCountries term is redundant.
	isUnknownCountry := entry.Country == unknownCountryCode
	isCountryAllowed := stringInSlice(entry.Country, a.countries) != a.blackListMode
	isAllowed := isCountryAllowed || (isUnknownCountry && a.allowUnknownCountries)

	if !isAllowed {
		switch {
		case isUnknownCountry && !a.allowUnknownCountries:
			a.infoLogger.Printf(
				"%s: request denied [%s] for country [%s] due to: unknown country",
				a.name,
				requestIPAddr,
				entry.Country)
		case !isCountryAllowed:
			a.infoLogger.Printf(
				"%s: request denied [%s] for country [%s] due to: country is not allowed",
				a.name,
				requestIPAddr,
				entry.Country)
		default:
			a.infoLogger.Printf(
				"%s: request denied [%s] for country [%s]",
				a.name,
				requestIPAddr,
				entry.Country)
		}

		return false, entry.Country
	}

	if a.logAllowedRequests {
		a.infoLogger.Printf("%s: request allowed [%s] for country [%s]", a.name, requestIPAddr, entry.Country)
	}

	return true, entry.Country
}

// handleLookupError applies the configured allow/deny policy to a failed
// country lookup: any API failure allows the request when ignoreApiFailures is
// set, a timeout allows it when ignoreApiTimeout is set, anything else denies.
func (a *GeoBlock) handleLookupError(err error, requestIPAddr *net.IP) bool {
	if a.ignoreAPIFailures {
		a.infoLogger.Printf("%s: request allowed [%s] due to API failure", a.name, requestIPAddr)
		return true
	}

	if os.IsTimeout(err) && a.ignoreAPITimeout {
		a.infoLogger.Printf("%s: request allowed [%s] due to API timeout", a.name, requestIPAddr)
		return true
	}

	a.infoLogger.Printf("%s: request denied [%s] due to error: %s", a.name, requestIPAddr, err)
	return false
}

// handleCachedLookupFailure applies the same allow/deny policy as
// handleLookupError, but from a negatively cached entry instead of a live
// error, so no time is spent waiting on the API.
func (a *GeoBlock) handleCachedLookupFailure(entry ipEntry, requestIPAddr *net.IP) bool {
	if a.ignoreAPIFailures {
		a.infoLogger.Printf("%s: request allowed [%s] due to cached API failure", a.name, requestIPAddr)
		return true
	}

	if entry.Failure == failureTimeout && a.ignoreAPITimeout {
		a.infoLogger.Printf("%s: request allowed [%s] due to cached API timeout", a.name, requestIPAddr)
		return true
	}

	a.infoLogger.Printf("%s: request denied [%s] due to cached API failure", a.name, requestIPAddr)
	return false
}

func (a *GeoBlock) cachedRequestIP(requestIPAddr *net.IP, req *http.Request) (bool, string) {
	ipAddressString := requestIPAddr.String()
	cacheEntry, ok := a.database.Get(ipAddressString)

	var entry ipEntry
	var err error
	if !ok {
		entry, err = a.createNewIPEntry(req, ipAddressString)
		if err != nil {
			return false, ""
		}
	} else {
		entry = cacheEntry.(ipEntry)
		// order has changed
		a.ipDatabasePersistence.MarkDirty()
	}

	if a.logAPIRequests {
		a.infoLogger.Printf("%s: [%s] Loaded from database: %s", a.name, ipAddressString, formatIPEntry(entry))
	}

	// check if existing entry is older than the configured cache TTL, if so update the entry
	if a.shouldRefreshEntry(entry) {
		entry, err = a.createNewIPEntry(req, ipAddressString)
		if err != nil {
			return false, ""
		}
	}

	// a negatively cached failure carries no country to report
	if entry.Failure != failureNone {
		return false, ""
	}

	return true, entry.Country
}

func (a *GeoBlock) collectRemoteIP(req *http.Request) ([]*net.IP, error) {
	var ipList []*net.IP

	splitFn := func(c rune) bool {
		return c == ','
	}

	xForwardedForValue := req.Header.Get(xForwardedFor)
	xForwardedForIPs := strings.FieldsFunc(xForwardedForValue, splitFn)

	xRealIPValue := req.Header.Get(xRealIP)
	xRealIPList := strings.FieldsFunc(xRealIPValue, splitFn)

	// Deny connection if the number of IP entries is larger than the allowed.
	if ipCount := len(xForwardedForIPs) + len(xRealIPList); ipCount > maxRequestIPCount {
		return nil, fmt.Errorf("too many IP addresses in request headers (%d, limit %d)", ipCount, maxRequestIPCount)
	}

	for _, value := range xForwardedForIPs {
		value = strings.Trim(value, " ")
		ipAddress, err := parseIP(value)
		if err != nil {
			return ipList, fmt.Errorf("parsing failed: %s", err)
		}

		ipList = append(ipList, &ipAddress)
	}

	for _, value := range xRealIPList {
		value = strings.Trim(value, " ")
		ipAddress, err := parseIP(value)
		if err != nil {
			return ipList, fmt.Errorf("parsing failed: %s", err)
		}

		ipList = append(ipList, &ipAddress)
	}

	return ipList, nil
}

func (a *GeoBlock) createNewIPEntry(req *http.Request, ipAddressString string) (ipEntry, error) {
	var entry ipEntry

	country, err := a.getCountryCode(req, ipAddressString)
	if err != nil {
		// If the request was canceled, do not cache the result, since it does
		// not say anything about the health of the API.
		if errors.Is(err, context.Canceled) {
			return entry, err
		}

		// Negatively cache the failure so requests within failureCacheTTL
		// replay the allow/deny policy without another API round trip.
		failure := failureGeneric
		if os.IsTimeout(err) {
			failure = failureTimeout
		}
		entry = ipEntry{Failure: failure, Timestamp: time.Now()}
		a.database.Add(ipAddressString, entry)
		a.ipDatabasePersistence.MarkDirty()

		return entry, err
	}

	entry = ipEntry{Country: country, Timestamp: time.Now()}
	a.database.Add(ipAddressString, entry)
	a.ipDatabasePersistence.MarkDirty() // new entry in the cache

	if a.logAPIRequests {
		a.infoLogger.Printf("%s: [%s] added to database: %s", a.name, ipAddressString, formatIPEntry(entry))
	}

	return entry, nil
}

func (a *GeoBlock) getCountryCode(req *http.Request, ipAddressString string) (string, error) {
	if len(a.iPGeolocationHTTPHeaderField) != 0 {
		country, err := a.readIPGeolocationHTTPHeader(req, a.iPGeolocationHTTPHeaderField)
		if err == nil {
			return country, nil
		}

		a.infoLogger.Printf(
			"%s: Failed to read country from HTTP header field [%s], continuing with API lookup.",
			a.name,
			a.iPGeolocationHTTPHeaderField,
		)
	}

	country, err := a.lookupCountry(req.Context(), ipAddressString)
	if err != nil {
		if !os.IsTimeout(err) && !a.ignoreAPITimeout {
			a.infoLogger.Printf("%s: %s", a.name, err)
		}
		return "", err
	}

	return country, nil
}

// lookupCall is one API lookup in flight. Requests for the same IP that arrive
// while it runs wait for its result instead of calling the API themselves.
type lookupCall struct {
	done    chan struct{}
	country string
	err     error
}

// lookupGroup tracks the API lookups in flight, by IP address.
type lookupGroup struct {
	mu    sync.Mutex
	calls map[string]*lookupCall
}

// lookupCountry calls the API once per IP at a time. A page load from a new
// client sends many requests at once; without this each one would query the
// API, which multiplies the load on it and the chance of a timeout.
func (a *GeoBlock) lookupCountry(ctx context.Context, ipAddress string) (string, error) {
	for {
		a.lookups.mu.Lock()
		call, inFlight := a.lookups.calls[ipAddress]
		if !inFlight {
			call = &lookupCall{done: make(chan struct{})}
			a.lookups.calls[ipAddress] = call
		}
		a.lookups.mu.Unlock()

		if !inFlight {
			call.country, call.err = a.callGeoJS(ctx, ipAddress)

			a.lookups.mu.Lock()
			delete(a.lookups.calls, ipAddress)
			a.lookups.mu.Unlock()
			close(call.done)

			return call.country, call.err
		}

		select {
		case <-call.done:
		case <-ctx.Done():
			return "", ctx.Err()
		}

		// The request that ran the lookup went away. That says nothing
		// about this request, so it runs a lookup of its own.
		if errors.Is(call.err, context.Canceled) && ctx.Err() == nil {
			continue
		}

		return call.country, call.err
	}
}

// newAPIClient builds the shared HTTP client for country lookups. All calls go
// to the single configured API host, so the transport keeps a larger idle
// connection pool than the default to avoid TLS handshakes on bursts.
func newAPIClient(timeoutMs int) *http.Client {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.MaxIdleConnsPerHost = apiMaxIdleConnsPerHost

	return &http.Client{
		Timeout:   time.Millisecond * time.Duration(timeoutMs),
		Transport: transport,
	}
}

func (a *GeoBlock) callGeoJS(ctx context.Context, ipAddress string) (string, error) {
	apiURI := strings.Replace(a.apiURI, "{ip}", ipAddress, 1)
	if a.logAPIRequests {
		a.infoLogger.Printf("%s: Sending request to %s", a.name, apiURI)
	}
	// The lookup runs on behalf of the incoming request: when its client goes
	// away, the context cancels the API call instead of letting it run on.
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, apiURI, nil)
	if err != nil {
		return "", err
	}

	res, err := a.apiClient.Do(req)
	if err != nil {
		return "", err
	}
	responseLimit := int64(maxAPIResponseBytes)
	if len(a.apiCountryField) > 0 {
		responseLimit = maxJSONAPIResponseBytes
	}
	defer func() {
		// Drain (bounded) so the keep-alive connection can be reused.
		_, _ = io.Copy(io.Discard, io.LimitReader(res.Body, responseLimit))
		_ = res.Body.Close()
	}()

	if res.StatusCode != http.StatusOK {
		return "", fmt.Errorf("API response status code: %d", res.StatusCode)
	}

	// Never buffer more than a plausible response. An oversized body fails the
	// length check below instead of exhausting memory.
	body, err := io.ReadAll(io.LimitReader(res.Body, responseLimit))
	if err != nil {
		return "", err
	}

	sb := string(body)
	countryCode := strings.TrimSuffix(sb, "\n")

	if len(a.apiCountryField) > 0 {
		var known bool
		countryCode, known, err = readJSONCountryField(body, a.apiCountryField)
		if err != nil {
			return "", err
		}
		if !known {
			return unknownCountryCode, nil
		}
	}

	// api response for unknown country
	if countryCode == a.unknownCountryCode {
		return unknownCountryCode, nil
	}

	if len(countryCode) != countryCodeLength {
		return "", fmt.Errorf("API response has more or less than 2 characters")
	}

	if a.logAPIRequests {
		a.infoLogger.Printf("%s: Country [%s] for ip %s fetched from %s", a.name, countryCode, ipAddress, apiURI)
	}

	return countryCode, nil
}

// readJSONCountryField reads the country code from a top-level field of a JSON
// API response. A null field means the API has no country for the address.
func readJSONCountryField(body []byte, field string) (string, bool, error) {
	var response map[string]interface{}
	if err := json.Unmarshal(body, &response); err != nil {
		return "", false, fmt.Errorf("API response is not a JSON object: %w", err)
	}

	value, ok := response[field]
	if !ok {
		return "", false, fmt.Errorf("API response has no field %q", field)
	}
	if value == nil {
		return "", false, nil
	}

	countryCode, ok := value.(string)
	if !ok {
		return "", false, fmt.Errorf("API response field %q is not a string", field)
	}

	return countryCode, true, nil
}

func (a *GeoBlock) readIPGeolocationHTTPHeader(req *http.Request, name string) (string, error) {
	countryCode := req.Header.Get(name)

	if len([]rune(countryCode)) != countryCodeLength {
		return "", fmt.Errorf("API response has more or less than 2 characters")
	}

	return countryCode, nil
}

func stringInSlice(a string, list []string) bool {
	for _, b := range list {
		if b == a {
			return true
		}
	}

	return false
}

func formatIPList(ips []*net.IP) string {
	parts := make([]string, 0, len(ips))
	for _, ip := range ips {
		parts = append(parts, ip.String())
	}
	return strings.Join(parts, ", ")
}

func ipInSlice(a net.IP, list []net.IP) bool {
	for _, b := range list {
		if b.Equal(a) {
			return true
		}
	}
	return false
}

func parseIP(addr string) (net.IP, error) {
	// Strip an optional port, e.g. "10.10.10.10:23200" or "[2001:db8::1]:23200".
	// net.SplitHostPort errors on a port-less address (both IPv4 and IPv6), in
	// which case we keep the original string.
	if host, _, err := net.SplitHostPort(addr); err == nil {
		addr = host
	}

	ipAddress := net.ParseIP(addr)

	if ipAddress == nil {
		return nil, fmt.Errorf("unable parse IP address from address [%s]", addr)
	}

	return ipAddress, nil
}

// https://stackoverflow.com/questions/41240761/check-if-ip-address-is-in-private-network-space
func initPrivateIPBlocks() []*net.IPNet {
	var privateIPBlocks []*net.IPNet

	for _, cidr := range []string{
		"127.0.0.0/8",    // IPv4 loopback
		"10.0.0.0/8",     // RFC1918
		"172.16.0.0/12",  // RFC1918
		"192.168.0.0/16", // RFC1918
		"169.254.0.0/16", // RFC3927 link-local
		"::1/128",        // IPv6 loopback
		"fe80::/10",      // IPv6 link-local
		"fc00::/7",       // IPv6 unique local addr
	} {
		_, block, err := net.ParseCIDR(cidr)
		if err != nil {
			panic(fmt.Errorf("parse error on %q: %v", cidr, err))
		}
		privateIPBlocks = append(privateIPBlocks, block)
	}

	return privateIPBlocks
}

func isPrivateIP(ip net.IP, privateIPBlocks []*net.IPNet) bool {
	if ip.IsLoopback() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() {
		return true
	}

	for _, block := range privateIPBlocks {
		if block.Contains(ip) {
			return true
		}
	}

	return false
}

func getHTTPStatusCodeDeniedRequest(code int) (int, error) {
	if code != 0 {
		// check if given status code is valid
		if len(http.StatusText(code)) == 0 {
			return 0, fmt.Errorf("invalid denied request status code supplied")
		}

		return code, nil
	}

	return defaultDeniedRequestHTTPStatusCode, nil
}

func parseAllowedIPAddresses(entries []string) ([]net.IP, []*net.IPNet, error) {
	var allowedIPAddresses []net.IP
	var allowedIPRanges []*net.IPNet

	for _, ipAddressEntry := range entries {
		ipAddressEntry = strings.Trim(ipAddressEntry, " ")
		// Attempt to parse as CIDR
		ip, ipBlock, err := net.ParseCIDR(ipAddressEntry)
		if err == nil {
			allowedIPAddresses = append(allowedIPAddresses, ip)
			allowedIPRanges = append(allowedIPRanges, ipBlock)
			continue
		}

		// Attempt to parse as a single IP address
		ipAddress := net.ParseIP(ipAddressEntry)
		if ipAddress == nil {
			return nil, nil, fmt.Errorf("invalid allowed IP address or CIDR range [%s]", ipAddressEntry)
		}
		allowedIPAddresses = append(allowedIPAddresses, ipAddress)
	}

	return allowedIPAddresses, allowedIPRanges, nil
}

func compileExcludedPathPatterns(patterns []string) ([]*regexp.Regexp, error) {
	var regexps []*regexp.Regexp

	for _, pattern := range patterns {
		pattern = strings.Trim(pattern, " ")
		regex, err := regexp.Compile(pattern)
		if err != nil {
			return nil, fmt.Errorf("invalid regex pattern [%s]: %w", pattern, err)
		}
		regexps = append(regexps, regex)
	}

	return regexps, nil
}

func printConfiguration(name string, config *Config, logger *log.Logger) {
	logger.Printf("%s: allow local IPs: %t", name, config.AllowLocalRequests)
	logger.Printf("%s: log local requests: %t", name, config.LogLocalRequests)
	logger.Printf("%s: log allowed requests: %t", name, config.LogAllowedRequests)
	logger.Printf("%s: log api requests: %t", name, config.LogAPIRequests)
	if len(config.IPGeolocationHTTPHeaderField) == 0 {
		logger.Printf("%s: use custom HTTP header field for country lookup: %t", name, false)
	} else {
		logger.Printf("%s: use custom HTTP header field for country lookup: %t [%s]",
			name,
			true,
			config.IPGeolocationHTTPHeaderField,
		)
	}
	logger.Printf("%s: API uri: %s", name, config.API)
	if len(config.APICountryField) > 0 {
		logger.Printf("%s: API country field: %s", name, config.APICountryField)
	}
	logger.Printf("%s: API timeout: %d", name, config.APITimeoutMs)
	logger.Printf("%s: ignore API timeout: %t", name, config.IgnoreAPITimeout)
	logger.Printf("%s: ignore API failures: %t", name, config.IgnoreAPIFailures)
	logger.Printf("%s: X-Forwarded-For reverse proxy: %t", name, config.XForwardedForReverseProxy)
	logger.Printf("%s: cache size: %d", name, config.CacheSize)
	logger.Printf("%s: cache ttl seconds: %d", name, config.CacheTTLSeconds)
	logger.Printf("%s: force monthly update: %t", name, config.ForceMonthlyUpdate)
	logger.Printf("%s: allow unknown countries: %t", name, config.AllowUnknownCountries)
	logger.Printf("%s: unknown country api response: %s", name, config.UnknownCountryAPIResponse)
	logger.Printf("%s: blacklist mode: %t", name, config.BlackListMode)
	logger.Printf("%s: add country header: %t", name, config.AddCountryHeader)
	logger.Printf("%s: countries: %v", name, config.Countries)
	logger.Printf("%s: allowed IP addresses: %v", name, config.AllowedIPAddresses)
	logger.Printf("%s: Denied request status code: %d", name, config.HTTPStatusCodeDeniedRequest)
	logger.Printf("%s: Log file path: %s", name, config.LogFilePath)
	logger.Printf("%s: IP database cache path: %s", name, config.IPDatabaseCachePath)
	if len(config.RedirectURLIfDenied) != 0 {
		logger.Printf("%s: Redirect URL on denied requests: %s", name, config.RedirectURLIfDenied)
	}
	if len(config.ExcludedPathPatterns) > 0 {
		logger.Printf("%s: Excluded path patterns: %v", name, config.ExcludedPathPatterns)
	}
}
