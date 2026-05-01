package main

import (
	"encoding/json"
	"fmt"
	"math"
	"math/rand"
	"net/http"
	"sync"
	"time"
)

type Payment struct {
	ID            int     `json:"id"`
	Time          string  `json:"time"`
	Timestamp     int64   `json:"timestamp"`
	Amount        float64 `json:"amount"`
	Baseline      float64 `json:"baseline"`
	VelocityScore float64 `json:"velocityScore"`
	RuleScore     float64 `json:"ruleScore"`
	MLProbability float64 `json:"mlProbability"`
	LLR           float64 `json:"llr"`
	CUSUM         float64 `json:"cusum"`
	Decision      string  `json:"decision"`
	IsFraud       bool    `json:"isFraud"`
	AttackMode    bool    `json:"attackMode"`
	IsTau         bool    `json:"isTau"`
}

var (
	mu              sync.Mutex
	payments        []Payment
	id              = 0
	baseline        = 100.0
	cusum           = 0.0
	attackMode      = false
	attackRemaining = 0
	tauDetected     = false
)

const (
	alpha             = 0.06
	normalSigma       = 20.0
	fraudShift        = 60.0
	velocityWindowSec = 15

	stepUpThreshold  = 2.0
	reviewThreshold  = 4.5
	declineThreshold = 8.0

	maxPaymentsHistory = 140
	serverAddress      = ":8080"
	staticDir          = "./static"
)

func sigmoid(x float64) float64 {
	return 1.0 / (1.0 + math.Exp(-x))
}

func safeLogit(p float64) float64 {
	eps := 1e-6
	p = math.Max(eps, math.Min(1.0-eps, p))
	return math.Log(p / (1.0 - p))
}

func velocityScore(now int64) float64 {
	count := 0
	for _, p := range payments {
		if now-p.Timestamp <= velocityWindowSec {
			count++
		}
	}
	if count <= 3 {
		return 0
	}
	return math.Log1p(float64(count - 3))
}

func ruleScore(isAttack bool) float64 {
	if isAttack && rand.Float64() < 0.25 {
		return 1.2
	}
	if rand.Float64() < 0.04 {
		return 1.0
	}
	return 0
}

func mlScore(amountZ, velocity, rule float64) float64 {
	raw := -3.0 + 0.85*amountZ + 1.10*velocity + 0.90*rule
	return sigmoid(raw)
}

func decisionByCUSUM(s float64) string {
	if s > declineThreshold {
		return "DECLINE"
	}
	if s > reviewThreshold {
		return "REVIEW"
	}
	if s > stepUpThreshold {
		return "STEP_UP_AUTH"
	}
	return "APPROVE"
}

func maybeStartAttack() {
	if attackMode {
		return
	}
	if rand.Float64() < 0.08 {
		attackMode = true
		attackRemaining = 8 + rand.Intn(8)
		tauDetected = false
	}
}

func generatePayment() Payment {
	mu.Lock()
	defer mu.Unlock()

	id++
	now := time.Now().Unix()

	maybeStartAttack()

	isAttack := attackMode
	isFraud := isAttack

	amount := baseline + normalSigma*rand.NormFloat64()
	if amount < 1 {
		amount = 1
	}

	if isAttack {
		step := float64(16 - attackRemaining)
		if step < 0 {
			step = 0
		}
		amount += fraudShift + step*12 + rand.Float64()*35
	}

	amountZ := math.Abs(amount-baseline) / normalSigma
	vel := velocityScore(now)
	rule := ruleScore(isAttack)

	pFraud := mlScore(amountZ, vel, rule)
	llr := safeLogit(pFraud)

	oldCUSUM := cusum
	cusum = math.Max(0, cusum+llr)

	decision := decisionByCUSUM(cusum)

	isTau := false
	if isAttack && !tauDetected && oldCUSUM <= stepUpThreshold && cusum > stepUpThreshold {
		isTau = true
		tauDetected = true
	}

	p := Payment{
		ID:            id,
		Time:          time.Now().Format("15:04:05"),
		Timestamp:     now,
		Amount:        amount,
		Baseline:      baseline,
		VelocityScore: vel,
		RuleScore:     rule,
		MLProbability: pFraud,
		LLR:           llr,
		CUSUM:         cusum,
		Decision:      decision,
		IsFraud:       isFraud,
		AttackMode:    isAttack,
		IsTau:         isTau,
	}

	if decision == "APPROVE" {
		baseline = (1-alpha)*baseline + alpha*amount
	}

	payments = append(payments, p)
	if len(payments) > 140 {
		payments = payments[len(payments)-140:]
	}

	if attackMode {
		attackRemaining--
		if attackRemaining <= 0 {
			attackMode = false
		}
	}

	return p
}

func apiPayments(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}

	mu.Lock()
	defer mu.Unlock()

	writeJSON(w, http.StatusOK, payments)
}

func apiNext(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodPost {
		writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}

	payment := generatePayment()

	writeJSON(w, http.StatusOK, payment)
}

func writeJSON(w http.ResponseWriter, statusCode int, payload any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(statusCode)

	if err := json.NewEncoder(w).Encode(payload); err != nil {
		fmt.Println("JSON encode error:", err)
	}
}

func writeJSONError(w http.ResponseWriter, statusCode int, message string) {
	writeJSON(w, statusCode, map[string]string{
		"error": message,
	})
}

func registerRoutes() {
	http.HandleFunc("/api/payments", apiPayments)
	http.HandleFunc("/api/next", apiNext)

	fileServer := http.FileServer(http.Dir(staticDir))
	http.Handle("/", fileServer)
}

func seedInitialPayments(count int) {
	for i := 0; i < count; i++ {
		generatePayment()
	}
}

func main() {
	rand.Seed(time.Now().UnixNano())

	seedInitialPayments(20)
	registerRoutes()

	fmt.Println("Dashboard started:")
	fmt.Println("http://localhost:8080")

	if err := http.ListenAndServe(serverAddress, nil); err != nil {
		fmt.Println("Server error:", err)
	}
}
