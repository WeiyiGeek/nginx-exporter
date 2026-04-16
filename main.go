package main

import (
	"crypto/tls"
	"crypto/x509"
	"fmt"
	"io/ioutil"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promhttp"
)

// 定义支持的模块类型
const (
	ModuleNginx  = "nginx"
	ModuleApache = "apache"
)

// ServerCollector 采集Web服务器状态指标的通用接口
type ServerCollector interface {
	prometheus.Collector
	FetchStatus() error
	//GetUpMetric() prometheus.Gauge
	//GetScrapeDuration() prometheus.Gauge
	//GetRequestDuration() prometheus.Histogram
	//GetScrapeRequestsTotal() prometheus.Counter
	//GetScrapeErrorsTotal() prometheus.Counter
}

// BaseCollector 基础采集器，包含通用指标
type BaseCollector struct {
	// 通用指标
	upMetric            prometheus.Gauge
	scrapeDuration      prometheus.Gauge
	requestDuration     prometheus.Histogram
	scrapeRequestsTotal prometheus.Counter
	scrapeErrorsTotal   prometheus.Counter

	// 目标URL和认证信息
	targetURL string
	basicAuth string
	module    string
}

// NewBaseCollector 创建基础采集器
func NewBaseCollector(targetURL, basicAuth, module string) *BaseCollector {
	return &BaseCollector{
		targetURL: targetURL,
		basicAuth: basicAuth,
		module:    module,

		upMetric: prometheus.NewGauge(prometheus.GaugeOpts{
			Name:        "nginx_up",
			Help:        "Whether the server status endpoint is up (1) or down (0)",
			ConstLabels: prometheus.Labels{"module": module},
		}),
		scrapeDuration: prometheus.NewGauge(prometheus.GaugeOpts{
			Name:        "nginx_scrape_duration_seconds",
			Help:        "Duration of the last scrape of server status endpoint",
			ConstLabels: prometheus.Labels{"module": module},
		}),
		requestDuration: prometheus.NewHistogram(prometheus.HistogramOpts{
			Name:        "nginx_request_duration_seconds",
			Help:        "Histogram of request durations for server status endpoint",
			Buckets:     prometheus.DefBuckets,
			ConstLabels: prometheus.Labels{"module": module},
		}),
		scrapeRequestsTotal: prometheus.NewCounter(prometheus.CounterOpts{
			Name:        "nginx_scrape_requests_total",
			Help:        "Total number of scrape requests made to server status endpoint",
			ConstLabels: prometheus.Labels{"module": module},
		}),
		scrapeErrorsTotal: prometheus.NewCounter(prometheus.CounterOpts{
			Name:        "nginx_scrape_errors_total",
			Help:        "Total number of scrape errors from server status endpoint",
			ConstLabels: prometheus.Labels{"module": module},
		}),
	}
}

// Describe 实现prometheus.Collector接口
func (b *BaseCollector) Describe(ch chan<- *prometheus.Desc) {
	b.upMetric.Describe(ch)
	b.scrapeDuration.Describe(ch)
	b.requestDuration.Describe(ch)
	b.scrapeRequestsTotal.Describe(ch)
	b.scrapeErrorsTotal.Describe(ch)
}

// Collect 实现prometheus.Collector接口
func (b *BaseCollector) Collect(ch chan<- prometheus.Metric) {
	b.upMetric.Collect(ch)
	b.scrapeDuration.Collect(ch)
	b.requestDuration.Collect(ch)
	b.scrapeRequestsTotal.Collect(ch)
	b.scrapeErrorsTotal.Collect(ch)
}

// NginxCollector Nginx采集器
type NginxCollector struct {
	*BaseCollector

	// Nginx特定指标
	activeConnections  prometheus.Gauge
	acceptsTotal       prometheus.Counter
	handledTotal       prometheus.Counter
	requestsTotal      prometheus.Counter
	readingConnections prometheus.Gauge
	writingConnections prometheus.Gauge
	waitingConnections prometheus.Gauge

	// 存储解析后的值
	accepts  float64
	handled  float64
	requests float64
}

// NewNginxCollector 创建Nginx采集器
func NewNginxCollector(base *BaseCollector) *NginxCollector {
	return &NginxCollector{
		BaseCollector: base,

		activeConnections: prometheus.NewGauge(prometheus.GaugeOpts{
			Name:        "nginx_connections_active",
			Help:        "Number of active connections",
			ConstLabels: prometheus.Labels{"module": base.module},
		}),
		acceptsTotal: prometheus.NewCounter(prometheus.CounterOpts{
			Name:        "nginx_connections_accepts_total",
			Help:        "Total number of accepted connections",
			ConstLabels: prometheus.Labels{"module": base.module},
		}),
		handledTotal: prometheus.NewCounter(prometheus.CounterOpts{
			Name:        "nginx_connections_handled_total",
			Help:        "Total number of handled connections",
			ConstLabels: prometheus.Labels{"module": base.module},
		}),
		requestsTotal: prometheus.NewCounter(prometheus.CounterOpts{
			Name:        "nginx_http_requests_total",
			Help:        "Total number of HTTP requests",
			ConstLabels: prometheus.Labels{"module": base.module},
		}),
		readingConnections: prometheus.NewGauge(prometheus.GaugeOpts{
			Name:        "nginx_connections_reading",
			Help:        "Connections where nginx is reading the request header",
			ConstLabels: prometheus.Labels{"module": base.module},
		}),
		writingConnections: prometheus.NewGauge(prometheus.GaugeOpts{
			Name:        "nginx_connections_writing",
			Help:        "Connections where nginx is writing the response back to the client",
			ConstLabels: prometheus.Labels{"module": base.module},
		}),
		waitingConnections: prometheus.NewGauge(prometheus.GaugeOpts{
			Name:        "nginx_connections_waiting",
			Help:        "Idle keep-alive connections waiting for a request",
			ConstLabels: prometheus.Labels{"module": base.module},
		}),
	}
}

// Describe 实现prometheus.Collector接口
func (c *NginxCollector) Describe(ch chan<- *prometheus.Desc) {
	c.BaseCollector.Describe(ch)
	c.activeConnections.Describe(ch)
	c.acceptsTotal.Describe(ch)
	c.handledTotal.Describe(ch)
	c.requestsTotal.Describe(ch)
	c.readingConnections.Describe(ch)
	c.writingConnections.Describe(ch)
	c.waitingConnections.Describe(ch)
}

// FetchStatus 获取Nginx状态
func (c *NginxCollector) FetchStatus() error {
	startTime := time.Now()

	// 增加请求计数
	c.scrapeRequestsTotal.Inc()

	// 默认设置up为0，如果成功则改为1
	c.upMetric.Set(0)

	// 创建忽略证书校验的Transport
	tr := &http.Transport{
		TLSClientConfig: &tls.Config{
			InsecureSkipVerify: true,
			// 完全跳过主机名验证
			VerifyPeerCertificate: func(rawCerts [][]byte, verifiedChains [][]*x509.Certificate) error {
				return nil
			},
		},
	}

	// 客户参数
	client := &http.Client{
		Timeout:   5 * time.Second,
		Transport: tr,
	}

	// 创建请求
	req, err := http.NewRequest("GET", c.targetURL, nil)
	if err != nil {
		c.scrapeErrorsTotal.Inc()
		return fmt.Errorf("failed to create request: %v", err)
	}

	// 如果提供了basic auth认证信息，添加到请求头
	if c.basicAuth != "" {
		// req.SetBasicAuth(c.basicAuthUser, c.basicAuthPass)
		// auth := base64.StdEncoding.EncodeToString([]byte(c.basicAuthUser + ":" + c.basicAuthPass))
		req.Header.Add("Authorization", "Basic "+c.basicAuth)
	}

	// 发送请求
	resp, err := client.Do(req)
	if err != nil {
		c.scrapeErrorsTotal.Inc()
		return fmt.Errorf("failed to fetch nginx status: %v", err)
	}
	defer resp.Body.Close()

	// 检查HTTP状态码
	if resp.StatusCode != http.StatusOK {
		c.scrapeErrorsTotal.Inc()
		if resp.StatusCode == http.StatusUnauthorized {
			return fmt.Errorf("basic authentication failed (401 Unauthorized)")
		}
		return fmt.Errorf("nginx status returned non-200 status: %d", resp.StatusCode)
	}

	body, err := ioutil.ReadAll(resp.Body)
	if err != nil {
		c.scrapeErrorsTotal.Inc()
		return fmt.Errorf("failed to read response body: %v", err)
	}

	// 解析Nginx stub_status输出
	err = c.parseNginxStatus(string(body))
	if err != nil {
		c.scrapeErrorsTotal.Inc()
		return err
	}

	// 采集成功，设置up为1
	c.upMetric.Set(1)

	// 记录请求耗时
	duration := time.Since(startTime).Seconds()
	c.scrapeDuration.Set(duration)
	c.requestDuration.Observe(duration)

	return nil
}

// parseNginxStatus 解析Nginx状态页面内容
func (c *NginxCollector) parseNginxStatus(body string) error {
	lines := strings.Split(body, "\n")
	foundActive := false
	foundStats := false
	foundConnections := false

	for i, line := range lines {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}

		// 解析第一行: Active connections
		if strings.HasPrefix(line, "Active connections:") {
			fields := strings.Fields(line)
			if len(fields) >= 3 {
				value, err := strconv.ParseFloat(fields[2], 64)
				if err == nil {
					c.activeConnections.Set(value)
					foundActive = true
				}
			}
			continue
		}

		// 解析第三行: accepts handled requests
		if i >= 2 && strings.Contains(lines[i-1], "server accepts handled requests") {
			fields := strings.Fields(line)
			if len(fields) >= 3 {
				accepts, err1 := strconv.ParseFloat(fields[0], 64)
				handled, err2 := strconv.ParseFloat(fields[1], 64)
				requests, err3 := strconv.ParseFloat(fields[2], 64)

				if err1 == nil && err2 == nil && err3 == nil {
					c.accepts = accepts
					c.handled = handled
					c.requests = requests

					// 设置计数器值
					c.acceptsTotal.Add(accepts)
					c.handledTotal.Add(handled)
					c.requestsTotal.Add(requests)
					foundStats = true
				}
			}
			continue
		}

		// 解析最后一行: Reading/Writing/Waiting
		if strings.Contains(line, "Reading:") && strings.Contains(line, "Writing:") && strings.Contains(line, "Waiting:") {
			fields := strings.Fields(line)
			for j, field := range fields {
				if field == "Reading:" && j+1 < len(fields) {
					value, err := strconv.ParseFloat(fields[j+1], 64)
					if err == nil {
						c.readingConnections.Set(value)
					}
				} else if field == "Writing:" && j+1 < len(fields) {
					value, err := strconv.ParseFloat(fields[j+1], 64)
					if err == nil {
						c.writingConnections.Set(value)
					}
				} else if field == "Waiting:" && j+1 < len(fields) {
					value, err := strconv.ParseFloat(fields[j+1], 64)
					if err == nil {
						c.waitingConnections.Set(value)
						foundConnections = true
					}
				}
			}
		}
	}

	// 检查是否解析到所有必要的数据
	if !foundActive || !foundStats || !foundConnections {
		return fmt.Errorf("failed to parse all required fields from nginx status")
	}

	return nil
}

// Collect 实现prometheus.Collector接口
func (c *NginxCollector) Collect(ch chan<- prometheus.Metric) {
	// 采集Nginx状态数据
	err := c.FetchStatus()
	if err != nil {
		fmt.Printf("Error fetching nginx status from %s: %v\n", c.targetURL, err)
	}

	// 收集Nginx特定指标
	c.activeConnections.Collect(ch)
	c.acceptsTotal.Collect(ch)
	c.handledTotal.Collect(ch)
	c.requestsTotal.Collect(ch)
	c.readingConnections.Collect(ch)
	c.writingConnections.Collect(ch)
	c.waitingConnections.Collect(ch)

	// 收集基础指标
	c.BaseCollector.Collect(ch)
}

// probeHandler 处理/probe请求
func probeHandler(w http.ResponseWriter, r *http.Request) {
	// 记录整个handler的处理时间
	startTime := time.Now()

	// 只允许GET请求
	if r.Method != http.MethodGet {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	// 获取module参数
	module := r.URL.Query().Get("module")
	if module == "" {
		module = ModuleNginx // 默认使用nginx
	}

	// 验证module参数
	if module != ModuleNginx {
		http.Error(w, "Invalid module parameter. Supported modules: nginx", http.StatusBadRequest)
		return
	}

	// 获取target参数
	target := r.URL.Query().Get("target")
	if target == "" {
		http.Error(w, "Missing target parameter", http.StatusBadRequest)
		return
	}

	// 获取basic auth参数
	basicAuth := r.URL.Query().Get("auth")

	// 创建基础采集器
	baseCollector := NewBaseCollector(target, basicAuth, module)

	// 根据module创建对应的采集器
	var collector ServerCollector
	switch module {
	case ModuleNginx:
		collector = NewNginxCollector(baseCollector)
	// case ModuleApache:
	// 	collector = NewApacheCollector(baseCollector)
	default:
		http.Error(w, "Unsupported module", http.StatusBadRequest)
		return
	}

	// 创建注册表
	registry := prometheus.NewRegistry()
	registry.MustRegister(collector)

	// 使用promhttp.HandlerFor生成指标
	h := promhttp.HandlerFor(registry, promhttp.HandlerOpts{})
	h.ServeHTTP(w, r)

	// 记录整个请求的处理时间
	duration := time.Since(startTime).Seconds()
	fmt.Printf("Probe request for %s (module: %s) completed in %.3f seconds\n", target, module, duration)
}

func main() {
	// 创建路由
	mux := http.NewServeMux()

	// 注册probe端点
	mux.HandleFunc("/probe", probeHandler)

	// 可选的metrics端点，用于暴露采集器自身指标
	mux.Handle("/metrics", promhttp.Handler())

	// 启动HTTP服务器
	server := &http.Server{
		Addr:         ":8080",
		ReadTimeout:  15 * time.Second,
		WriteTimeout: 15 * time.Second,
		Handler:      mux,
	}

	go func() {
		fmt.Println("Scrape and analyze Nginx stub_status modules result by Nginx Exporter")
		fmt.Println("Github: https://github.com/weiyigeek/nginx-exporter")
		fmt.Println("Nginx Exporter is running on 0.0.0.0:8080")
		fmt.Println("Probe endpoint: /probe?module=<nginx>&target=<status-url>[&auth=base64 encode]")
		fmt.Println("Example: /probe?module=nginx&target=http://localhost/nginx_status")
		fmt.Println("Example: /probe?module=nginx&target=http[s]://localhost/nginx_status&auth=base64")

		if err := server.ListenAndServe(); err != nil {
			fmt.Printf("Error starting HTTP server: %v\n", err)
		}
	}()

	// 保持程序运行
	select {}
}
