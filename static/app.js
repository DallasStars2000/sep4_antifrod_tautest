const API_PAYMENTS_URL = "/api/payments";
const API_NEXT_PAYMENT_URL = "/api/next";

const AUTO_INTERVAL_MS = 600;

const CHART_CONFIG = {
    minMaxY: 9,
    paddingLeft: 45,
    paddingRight: 20,
    paddingTop: 25,
    paddingBottom: 35,
    chartWidthOffset: 75,
    chartHeightOffset: 70,
};

const THRESHOLDS = [
    {
        value: 2.0,
        color: "#60a5fa",
        label: "STEP_UP",
    },
    {
        value: 4.5,
        color: "#fbbf24",
        label: "REVIEW",
    },
    {
        value: 8.0,
        color: "#ef4444",
        label: "DECLINE",
    },
];

let auto = false;
let timer = null;

document.addEventListener("DOMContentLoaded", function () {
    document
        .getElementById("generateButton")
        .addEventListener("click", nextPayment);

    document
        .getElementById("autoButton")
        .addEventListener("click", toggleAuto);

    loadPayments();
});

async function loadPayments() {
    const response = await fetch(API_PAYMENTS_URL);
    const payments = await response.json();

    render(payments);
}

async function nextPayment() {
    await fetch(API_NEXT_PAYMENT_URL);
    await loadPayments();
}

function toggleAuto() {
    auto = !auto;

    if (auto) {
        timer = setInterval(nextPayment, AUTO_INTERVAL_MS);
        return;
    }

    clearInterval(timer);
    timer = null;
}

function render(data) {
    if (data.length === 0) {
        return;
    }

    const lastPayment = data[data.length - 1];

    updateCards(data, lastPayment);
    renderTable(data);
    drawChart(data);
}

function updateCards(data, lastPayment) {
    setText("total", data.length);
    setText("frauds", countFrauds(data));
    setText("tauCount", countTau(data));
    setText("mlp", lastPayment.mlProbability.toFixed(3));
    setText("llr", lastPayment.llr.toFixed(2));
    setText("cusum", lastPayment.cusum.toFixed(2));

    const decisionElement = document.getElementById("decision");

    decisionElement.innerText = lastPayment.decision;
    decisionElement.className = "value " + lastPayment.decision;
}

function setText(id, value) {
    document.getElementById(id).innerText = value;
}

function countFrauds(data) {
    return data.filter(function (payment) {
        return payment.isFraud;
    }).length;
}

function countTau(data) {
    return data.filter(function (payment) {
        return payment.isTau;
    }).length;
}

function renderTable(data) {
    const rowsElement = document.getElementById("rows");

    rowsElement.innerHTML = data
        .slice()
        .reverse()
        .map(createPaymentRow)
        .join("");
}

function createPaymentRow(payment) {
    const rowClass = getPaymentRowClass(payment);

    return `
        <tr class="${rowClass}">
            <td>${payment.time}</td>
            <td>${payment.id}</td>
            <td>${payment.amount.toFixed(2)}</td>
            <td>${payment.baseline.toFixed(2)}</td>
            <td>${payment.velocityScore.toFixed(2)}</td>
            <td>${payment.ruleScore.toFixed(2)}</td>
            <td>${payment.mlProbability.toFixed(3)}</td>
            <td>${payment.llr.toFixed(2)}</td>
            <td>${payment.cusum.toFixed(2)}</td>
            <td class="${payment.decision}">${payment.decision}</td>
            <td>${payment.attackMode}</td>
            <td>${payment.isTau ? "τ" : ""}</td>
        </tr>
    `;
}

function getPaymentRowClass(payment) {
    if (payment.isTau) {
        return "tau";
    }

    if (payment.attackMode) {
        return "attack";
    }

    return "";
}

function drawChart(data) {
    const canvas = document.getElementById("chart");
    const ctx = canvas.getContext("2d");

    clearChart(ctx, canvas);

    if (data.length < 2) {
        return;
    }

    const maxY = getMaxY(data);

    drawAxes(ctx, canvas);
    drawChartTitle(ctx);
    drawAttackBackground(ctx, canvas, data, maxY);
    drawCusumLine(ctx, canvas, data, maxY);
    drawThresholds(ctx, canvas, maxY);
    drawTauPoints(ctx, canvas, data, maxY);
}

function clearChart(ctx, canvas) {
    ctx.clearRect(0, 0, canvas.width, canvas.height);
}

function getMaxY(data) {
    return data.reduce(function (max, payment) {
        return Math.max(max, payment.cusum);
    }, CHART_CONFIG.minMaxY);
}

function getX(canvas, dataLength, index) {
    return (
        CHART_CONFIG.paddingLeft +
        index * ((canvas.width - CHART_CONFIG.chartWidthOffset) / (dataLength - 1))
    );
}

function getY(canvas, value, maxY) {
    return (
        canvas.height -
        CHART_CONFIG.paddingBottom -
        (value / maxY) * (canvas.height - CHART_CONFIG.chartHeightOffset)
    );
}

function drawAxes(ctx, canvas) {
    ctx.strokeStyle = "#6b7280";

    ctx.beginPath();
    ctx.moveTo(CHART_CONFIG.paddingLeft, CHART_CONFIG.paddingTop);
    ctx.lineTo(CHART_CONFIG.paddingLeft, canvas.height - CHART_CONFIG.paddingBottom);
    ctx.lineTo(canvas.width - CHART_CONFIG.paddingRight, canvas.height - CHART_CONFIG.paddingBottom);
    ctx.stroke();
}

function drawChartTitle(ctx) {
    ctx.fillStyle = "#e5e7eb";
    ctx.fillText(
        "CUSUM orange line; τ orange dot; purple background = hidden attack mode",
        50,
        18
    );
}

function drawAttackBackground(ctx, canvas, data, maxY) {
    data.forEach(function (payment, index) {
        if (!payment.attackMode) {
            return;
        }

        const x = getX(canvas, data.length, index);

        ctx.fillStyle = "rgba(124,58,237,0.18)";
        ctx.fillRect(x - 3, 25, 6, canvas.height - 60);
    });
}

function drawCusumLine(ctx, canvas, data, maxY) {
    ctx.strokeStyle = "#f59e0b";
    ctx.beginPath();

    data.forEach(function (payment, index) {
        const x = getX(canvas, data.length, index);
        const y = getY(canvas, payment.cusum, maxY);

        if (index === 0) {
            ctx.moveTo(x, y);
            return;
        }

        ctx.lineTo(x, y);
    });

    ctx.stroke();
}

function drawThresholds(ctx, canvas, maxY) {
    THRESHOLDS.forEach(function (threshold) {
        const y = getY(canvas, threshold.value, maxY);

        ctx.strokeStyle = threshold.color;

        ctx.beginPath();
        ctx.moveTo(CHART_CONFIG.paddingLeft, y);
        ctx.lineTo(canvas.width - CHART_CONFIG.paddingRight, y);
        ctx.stroke();

        ctx.fillStyle = threshold.color;
        ctx.fillText(threshold.label, canvas.width - 95, y - 4);
    });
}

function drawTauPoints(ctx, canvas, data, maxY) {
    data.forEach(function (payment, index) {
        if (!payment.isTau) {
            return;
        }

        const x = getX(canvas, data.length, index);
        const y = getY(canvas, payment.cusum, maxY);

        ctx.fillStyle = "#f97316";

        ctx.beginPath();
        ctx.arc(x, y, 7, 0, Math.PI * 2);
        ctx.fill();

        ctx.fillText("τ", x + 9, y - 8);
    });
}