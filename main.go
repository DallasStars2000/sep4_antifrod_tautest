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
    ID              int     `json:"id"`
    Time            string  `json:"time"`
    Timestamp       int64   `json:"timestamp"`
    Amount          float64 `json:"amount"`
    Baseline        float64 `json:"baseline"`
    VelocityScore   float64 `json:"velocityScore"`
    RuleScore       float64 `json:"ruleScore"`
    MLProbability   float64 `json:"mlProbability"`
    LLR             float64 `json:"llr"`
    CUSUM           float64 `json:"cusum"`
    Decision        string  `json:"decision"`
    IsFraud         bool    `json:"isFraud"`
    AttackMode      bool    `json:"attackMode"`
    IsTau           bool    `json:"isTau"`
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
	ID:              id,
	Time:            time.Now().Format("15:04:05"),
	Timestamp:       now,
	Amount:          amount,
	Baseline:        baseline,
	VelocityScore:   vel,
	RuleScore:       rule,
	MLProbability:   pFraud,
	LLR:             llr,
	CUSUM:           cusum,
	Decision:        decision,
	IsFraud:         isFraud,
	AttackMode:      isAttack,
	IsTau:           isTau,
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
    mu.Lock()
    defer mu.Unlock()
    w.Header().Set("Content-Type", "application/json")
    json.NewEncoder(w).Encode(payments)
}

func apiNext(w http.ResponseWriter, r *http.Request) {
    p := generatePayment()
    w.Header().Set("Content-Type", "application/json")
    json.NewEncoder(w).Encode(p)
}

func dashboard(w http.ResponseWriter, r *http.Request) {
    fmt.Fprint(w, page)
}

func main() {
    rand.Seed(time.Now().UnixNano())

    for i := 0; i < 20; i++ {
	generatePayment()
    }

    http.HandleFunc("/", dashboard)
    http.HandleFunc("/api/payments", apiPayments)
    http.HandleFunc("/api/next", apiNext)

    fmt.Println("Dashboard started:")
    fmt.Println("http://localhost:8080")

    if err := http.ListenAndServe(":8080", nil); err != nil {
	fmt.Println("Server error:", err)
    }
}

const page = `
<!DOCTYPE html>
<html>
<head>
<meta charset="UTF-8">
<title>Anti-Fraud CUSUM Tau</title>
<style>
body { font-family: Arial; background:#111827; color:#e5e7eb; margin:20px; }
h1 { color:#f9fafb; }
.cards { display:flex; gap:12px; flex-wrap:wrap; margin-bottom:14px; }
.card { background:#1f2937; padding:14px; border-radius:12px; min-width:135px; }
.value { font-size:22px; font-weight:bold; }
button { padding:10px 16px; border:0; border-radius:8px; background:#2563eb; color:white; font-size:16px; margin:10px 8px 12px 0; }
canvas { background:#030712; border-radius:12px; width:100%; max-width:1000px; margin-top:12px; }
table { width:100%; border-collapse:collapse; margin-top:18px; }
th,td { padding:7px; border-bottom:1px solid #374151; text-align:right; }
th:first-child,td:first-child { text-align:left; }
.APPROVE { color:#34d399; font-weight:bold; }
.STEP_UP_AUTH { color:#60a5fa; font-weight:bold; }
.REVIEW { color:#fbbf24; font-weight:bold; }
.DECLINE { color:#f87171; font-weight:bold; }
.attack { background:#4c1d95; }
.tau { background:#92400e; font-weight:bold; }
.note { color:#cbd5e1; }
</style>
</head>
<body>

<h1>Anti-Fraud: СЕП 4.1 Instant payment + τ Detection</h1>
<p class="note">τ = перша точка, де cuSUM перехрещує STEP_UP threshold.<br>**Фіолетовий фон = прихований режим атаки.</p>

<div class="cards">
<div class="card"><div>Total</div><div id="total" class="value">0</div></div>
<div class="card"><div style="background-color: darkred;" >Frauds</div><div id="frauds" class="value">0</div></div>
<div class="card"><div>Tau Count</div><div id="tauCount" class="value">0</div></div>
<div class="card"><div>ML Prob</div><div id="mlp" class="value">0</div></div>
<div class="card"><div>LLR</div><div id="llr" class="value">0</div></div>
<div class="card"><div>CUSUM</div><div id="cusum" class="value">0</div></div>
<div class="card"><div>Decision</div><div id="decision" class="value">-</div></div>
</div>

<button onclick="nextPayment()">Generate payment</button>
<button onclick="toggleAuto()">Auto mode</button>

<canvas id="chart" width="1000" height="280"></canvas>

<table>
<thead>
<tr>
<th>Time</th><th>ID</th><th>Amount</th><th>Baseline</th><th>Velocity</th><th>Rule</th><th>ML Prob</th><th>LLR</th><th>CUSUM</th><th>Decision</th><th>Attack</th><th>τ</th>
</tr>
</thead>
<tbody id="rows"></tbody>
</table>

<script>
let auto = false;
let timer = null;

async function loadPayments(){
    let r = await fetch("/api/payments");
    let d = await r.json();
    render(d);
}

async function nextPayment(){
    await fetch("/api/next");
    loadPayments();
}

function toggleAuto(){
    auto = !auto;
    if(auto){
        timer = setInterval(nextPayment, 600);
    } else {
        clearInterval(timer);
    }
}

function render(data){
    if(data.length === 0){ return; }

    let last = data[data.length - 1];

    document.getElementById("total").innerText = data.length;
    document.getElementById("frauds").innerText = data.filter(function(p){ return p.isFraud; }).length;
    document.getElementById("tauCount").innerText = data.filter(function(p){ return p.isTau; }).length;
    document.getElementById("mlp").innerText = last.mlProbability.toFixed(3);
    document.getElementById("llr").innerText = last.llr.toFixed(2);
    document.getElementById("cusum").innerText = last.cusum.toFixed(2);
    document.getElementById("decision").innerText = last.decision;
    document.getElementById("decision").className = "value " + last.decision;

    let rows = "";
    data.slice().reverse().forEach(function(p){
        let cls = "";
        if(p.isTau){ cls = "tau"; }
        else if(p.attackMode){ cls = "attack"; }

        rows += "<tr class='" + cls + "'>" +
        "<td>" + p.time + "</td>" +
        "<td>" + p.id + "</td>" +
        "<td>" + p.amount.toFixed(2) + "</td>" +
        "<td>" + p.baseline.toFixed(2) + "</td>" +
        "<td>" + p.velocityScore.toFixed(2) + "</td>" +
        "<td>" + p.ruleScore.toFixed(2) + "</td>" +
        "<td>" + p.mlProbability.toFixed(3) + "</td>" +
        "<td>" + p.llr.toFixed(2) + "</td>" +
        "<td>" + p.cusum.toFixed(2) + "</td>" +
        "<td class='" + p.decision + "'>" + p.decision + "</td>" +
        "<td>" + p.attackMode + "</td>" +
        "<td>" + (p.isTau ? "τ" : "") + "</td>" +
        "</tr>";
    });

    document.getElementById("rows").innerHTML = rows;
    drawChart(data);
}

function drawChart(data){
    let canvas = document.getElementById("chart");
    let ctx = canvas.getContext("2d");
    ctx.clearRect(0, 0, canvas.width, canvas.height);

    if(data.length < 2){ return; }

    let maxY = 9;
    data.forEach(function(p){
        if(p.cusum > maxY){ maxY = p.cusum; }
    });

    function x(i){
        return 45 + i * ((canvas.width - 75) / (data.length - 1));
    }

    function y(v){
        return canvas.height - 35 - (v / maxY) * (canvas.height - 70);
    }

    ctx.strokeStyle = "#6b7280";
    ctx.beginPath();
    ctx.moveTo(45, 25);
    ctx.lineTo(45, canvas.height - 35);
    ctx.lineTo(canvas.width - 20, canvas.height - 35);
    ctx.stroke();

    ctx.fillStyle = "#e5e7eb";
    ctx.fillText("CUSUM orange line; τ orange dot; purple background = hidden attack mode", 50, 18);

    data.forEach(function(p, i){
        if(p.attackMode){
            ctx.fillStyle = "rgba(124,58,237,0.18)";
            ctx.fillRect(x(i) - 3, 25, 6, canvas.height - 60);
        }
    });

    ctx.strokeStyle = "#f59e0b";
    ctx.beginPath();
    data.forEach(function(p, i){
        if(i === 0){ ctx.moveTo(x(i), y(p.cusum)); }
        else{ ctx.lineTo(x(i), y(p.cusum)); }
    });
    ctx.stroke();

    let thresholds = [
        [2.0, "#60a5fa", "STEP_UP"],
        [4.5, "#fbbf24", "REVIEW"],
        [8.0, "#ef4444", "DECLINE"]
    ];

    thresholds.forEach(function(item){
        let v = item[0];
        let c = item[1];
        let label = item[2];

        ctx.strokeStyle = c;
        ctx.beginPath();
        ctx.moveTo(45, y(v));
        ctx.lineTo(canvas.width - 20, y(v));
        ctx.stroke();

        ctx.fillStyle = c;
        ctx.fillText(label, canvas.width - 95, y(v) - 4);
    });

    data.forEach(function(p, i){
        if(p.isTau){
            ctx.fillStyle = "#f97316";
            ctx.beginPath();
            ctx.arc(x(i), y(p.cusum), 7, 0, Math.PI * 2);
            ctx.fill();

            ctx.fillStyle = "#f97316";
            ctx.fillText("τ", x(i) + 9, y(p.cusum) - 8);
        }
    });
}

loadPayments();
</script>

</body>
</html>
`