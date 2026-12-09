"use strict";

const $ = (id) => document.getElementById(id);

const pinnedSet = new Set(); // card IDs currently pinned

const state = {
  settings: { mode: "ru-en", count: 20, lesson: "", topic: "", all: false },
  activeTab: "lessons",
  queue: [],      // questions still to ask (wrong ones are re-added at the end)
  pos: 0,
  total: 0,       // unique cards in this session
  firstTry: 0,
  asked: new Set(),
  attempts: new Map(), // id -> number of answers given
  mastered: new Set(), // ids answered correctly at least once
  missed: new Map(),   // id -> {english, russian}
  turn: null,          // {firstAttempt, requeued} for the current answer
  current: null,
  answered: false,
  usedHint: false,
  lastResult: null,
};

// ---------- API ----------

async function api(path, body) {
  const res = await fetch(path, body
    ? { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify(body) }
    : undefined);
  const data = await res.json();
  if (!res.ok) throw new Error(data.error || res.statusText);
  return data;
}

// ---------- Screens ----------

function show(name) {
  for (const s of ["setup", "game", "results", "stats"]) $("screen-" + s).hidden = s !== name;
}

// ---------- Setup ----------

function bindChoice(containerId, key, parse = (v) => v) {
  const box = $(containerId);
  box.addEventListener("click", (e) => {
    const btn = e.target.closest("button");
    if (!btn) return;
    box.querySelectorAll("button").forEach((b) => b.classList.toggle("active", b === btn));
    state.settings[key] = parse(btn.dataset.value);
    saveSettings();
  });
}

function restoreChoice(containerId, value) {
  $(containerId).querySelectorAll("button[data-value]").forEach((b) =>
    b.classList.toggle("active", b.dataset.value === String(value)));
}

function saveSettings() {
  localStorage.setItem("cardlet.settings", JSON.stringify(state.settings));
}

function loadSettings() {
  try {
    const saved = JSON.parse(localStorage.getItem("cardlet.settings")) || {};
    Object.assign(state.settings, saved);
    if (saved.activeTab) state.activeTab = saved.activeTab;
  } catch { /* ignore */ }
  restoreChoice("mode", state.settings.mode);
  restoreChoice("count", state.settings.count);
  $("include-learned").checked = state.settings.all;
  activateTab(state.activeTab, false);
}

function makeTile(name, displayName, total, learned) {
  const btn = document.createElement("button");
  btn.className = "lesson";
  btn.dataset.value = name;
  btn.innerHTML = `<span></span><small></small>`;
  btn.firstChild.textContent = displayName;
  btn.lastChild.textContent = `${total} слов` + (learned ? ` · ${learned} изучено` : "");
  return btn;
}

async function loadLessons() {
  const box = $("lessons");
  try {
    const data = await api("/api/lessons");
    $("deck-info").textContent = `${data.total} слов`;
    const lessons = [{ name: "", total: data.total, learned: data.lessons.reduce((a, l) => a + l.learned, 0) }, ...data.lessons];
    box.innerHTML = "";
    for (const l of lessons) {
      box.appendChild(makeTile(l.name, l.name || "Все уроки", l.total, l.learned));
    }
    if (!lessons.some((l) => l.name === state.settings.lesson)) state.settings.lesson = "";
    restoreChoice("lessons", state.settings.lesson);
  } catch (err) {
    box.innerHTML = "";
    showSetupError(err.message);
  }
}

async function loadPinned() {
  const box = $("pinned");
  try {
    const data = await api("/api/pinned");
    pinnedSet.clear();
    (data.ids || []).forEach(id => pinnedSet.add(id));
    box.innerHTML = "";
    if (data.count === 0) {
      const msg = document.createElement("p");
      msg.className = "muted pinned-empty";
      msg.textContent = "Добавляй слова в повтор во время тренировки — нажми закладку после ответа";
      box.appendChild(msg);
    } else {
      const tile = makeTile("__pinned__", "Слова на повтор", data.count, 0);
      tile.classList.add("active");
      box.appendChild(tile);
    }
  } catch (err) {
    box.innerHTML = "";
    showSetupError(err.message);
  }
}

async function loadTopics() {
  const box = $("topics");
  try {
    const data = await api("/api/topics");
    const topics = data.topics || [];
    const totalWords = topics.reduce((a, t) => a + t.total, 0);
    const totalLearned = topics.reduce((a, t) => a + t.learned, 0);
    const all = [{ name: "", total: totalWords, learned: totalLearned }, ...topics];
    box.innerHTML = "";
    for (const t of all) {
      box.appendChild(makeTile(t.name, t.name || "Все темы", t.total, t.learned));
    }
    if (!topics.some((t) => t.name === state.settings.topic)) state.settings.topic = "";
    restoreChoice("topics", state.settings.topic);
  } catch (err) {
    box.innerHTML = "";
    showSetupError(err.message);
  }
}

function activateTab(tab, load = true) {
  state.activeTab = tab;
  $("tab-bar").querySelectorAll(".tab").forEach((b) =>
    b.classList.toggle("active", b.dataset.tab === tab));
  $("lessons").hidden = tab !== "lessons";
  $("topics").hidden = tab !== "topics";
  $("pinned").hidden = tab !== "pinned";
  if (load) {
    if (tab === "lessons") loadLessons();
    else if (tab === "topics") loadTopics();
    else loadPinned();
  }
  localStorage.setItem("cardlet.settings", JSON.stringify({ ...state.settings, activeTab: state.activeTab }));
}

function showSetupError(msg) {
  const el = $("setup-error");
  el.textContent = msg;
  el.hidden = !msg;
}

async function startSession(questions) {
  showSetupError("");
  if (!questions) {
    try {
      const req = { ...state.settings };
      if (state.activeTab === "pinned") {
        req.pinned = true;
        req.lesson = "";
        req.topic = "";
        req.all = true;
      } else if (state.activeTab === "topics") {
        req.lesson = "";
      } else {
        req.topic = "";
      }
      const data = await api("/api/session", req);
      questions = data.questions;
    } catch (err) {
      showSetupError(err.message);
      return;
    }
  }
  if (!questions.length) {
    showSetupError("Нет слов для тренировки. Попробуй другой урок или включи выученные слова.");
    show("setup");
    return;
  }
  Object.assign(state, {
    queue: questions.slice(),
    pos: 0,
    total: questions.length,
    firstTry: 0,
    asked: new Set(),
    attempts: new Map(),
    mastered: new Set(),
    missed: new Map(),
  });
  show("game");
  nextQuestion();
}

// ---------- Game ----------

function nextQuestion() {
  if (state.pos >= state.queue.length) return finish();
  const q = state.queue[state.pos];
  state.current = q;
  state.answered = false;
  state.usedHint = false;
  state.lastResult = null;

  const retry = state.asked.has(q.id);
  state.asked.add(q.id);

  $("q-dir").textContent = q.dir === "ru-en" ? "RU → EN" : "EN → RU";
  $("q-section").textContent = q.section || q.lesson || "";
  $("q-retry").hidden = !retry;
  $("q-prompt").textContent = q.prompt;
  $("q-transcription").textContent = q.transcription || "";
  $("q-speak").hidden = false;

  const input = $("answer");
  input.value = "";
  input.disabled = false;
  input.placeholder = q.dir === "ru-en" ? "Type in English…" : "Введи перевод на русский…";
  $("hint").hidden = true;
  $("actions").hidden = false;
  $("feedback").hidden = true;

  const card = $("card");
  card.className = "card";
  void card.offsetWidth; // restart animation
  card.classList.add("enter");

  updateProgress();
  input.focus();
}

// Progress = unique cards answered correctly; retries of wrong cards don't
// inflate the total.
function updateProgress() {
  const done = state.mastered.size;
  $("counter").textContent = `${done} / ${state.total}`;
  $("progress-bar").style.width = `${(done / state.total) * 100}%`;
}

function showHint() {
  if (state.answered) return;
  state.usedHint = true;
  const el = $("hint");
  el.textContent = state.current.hint;
  el.hidden = false;
  $("answer").focus();
}

async function submit(answer) {
  if (state.answered) return;
  const q = state.current;
  state.answered = true;
  $("answer").disabled = true;

  let r;
  try {
    r = await api("/api/check", { id: q.id, dir: q.dir, answer });
  } catch (err) {
    state.answered = false;
    $("answer").disabled = false;
    alert(err.message);
    return;
  }
  state.lastResult = r;

  const ok = r.verdict !== "wrong";
  const kind = r.verdict === "correct" ? "ok" : r.verdict === "typo" ? "warn" : "bad";
  const titles = {
    ok: state.usedHint ? "Верно (с подсказкой)" : "Верно!",
    warn: "Почти — правильное написание:",
    bad: answer ? "Неверно — правильный ответ:" : "Правильный ответ:",
  };

  $("fb-title").textContent = titles[kind];
  $("fb-answer").textContent = r.answer;
  $("fb-transcription").textContent = r.transcription || "";
  $("fb-example").innerHTML = mdBold(r.example || "");
  $("btn-override").hidden = ok || !answer;
  $("actions").hidden = true;
  $("hint").hidden = true;

  const fb = $("feedback");
  fb.className = "feedback " + kind;
  fb.hidden = false;

  // Update pin button state
  const isPinned = pinnedSet.has(q.id);
  $("btn-pin-text").textContent = isPinned ? "Из повтора" : "В повтор";
  $("btn-pin-icon").style.fill = isPinned ? "currentColor" : "none";
  $("btn-pin").dataset.cardId = q.id;

  const card = $("card");
  card.classList.remove("enter");
  card.classList.add(kind, ok ? "pop" : "shake");

  record(ok);
  updateProgress();
  $("btn-next").focus();
}

// record stores the outcome of the current attempt.
function record(ok) {
  const q = state.current;
  const n = state.attempts.get(q.id) || 0;
  state.attempts.set(q.id, n + 1);
  state.turn = { firstAttempt: n === 0, requeued: false };

  if (ok) {
    state.mastered.add(q.id);
    if (state.turn.firstAttempt && !state.usedHint) state.firstTry++;
    else markMissed();
  } else {
    markMissed();
    state.queue.push(q);
    state.turn.requeued = true;
  }
}

function markMissed() {
  const r = state.lastResult;
  state.missed.set(state.current.id, { english: r.english, russian: r.russian });
}

// override handles "Я был прав": the answer is counted as correct.
function override() {
  $("btn-override").hidden = true;
  const q = state.current;
  if (state.turn.requeued) state.queue.pop();
  state.mastered.add(q.id);
  if (state.turn.firstAttempt && !state.usedHint) {
    state.firstTry++;
    state.missed.delete(q.id);
  }
  $("feedback").className = "feedback ok";
  $("fb-title").textContent = "Засчитано";
  $("card").className = "card ok pop";
  updateProgress();
  $("btn-next").focus();
}

function next() {
  if (!state.answered) return;
  state.pos++;
  nextQuestion();
}

function finish() {
  $("progress-bar").style.width = "100%";
  const total = state.total;
  const pct = total ? Math.round((state.firstTry / total) * 100) : 0;

  $("res-title").textContent = pct === 100 ? "Идеально!" : pct >= 80 ? "Отлично!" : pct >= 50 ? "Хорошо!" : "Есть над чем поработать";
  $("res-pct").textContent = pct + "%";
  $("res-first").textContent = state.firstTry;
  $("res-missed").textContent = state.missed.size;
  $("res-total").textContent = total;

  const ring = $("ring-fg");
  ring.style.stroke = pct >= 80 ? "var(--ok)" : pct >= 50 ? "var(--accent)" : "var(--warn)";
  ring.style.strokeDashoffset = 326.7;
  requestAnimationFrame(() => requestAnimationFrame(() => {
    ring.style.strokeDashoffset = 326.7 * (1 - pct / 100);
  }));

  const list = $("missed-list");
  list.innerHTML = "";
  for (const m of state.missed.values()) {
    const li = document.createElement("li");
    li.innerHTML = "<b></b><span class='muted'></span>";
    li.firstChild.textContent = m.english;
    li.lastChild.textContent = m.russian;
    list.appendChild(li);
  }
  $("missed-panel").hidden = state.missed.size === 0;
  $("btn-retry-missed").hidden = state.missed.size === 0;

  show("results");
  $("btn-new").focus();
}

function retryMissed() {
  const ids = new Set(state.missed.keys());
  const seen = new Set();
  const qs = [];
  for (const q of state.queue) {
    if (ids.has(q.id) && !seen.has(q.id)) {
      seen.add(q.id);
      qs.push({ ...q });
    }
  }
  qs.sort(() => Math.random() - 0.5);
  startSession(qs);
}

// ---------- Helpers ----------

function mdBold(s) {
  const esc = s.replace(/[&<>"']/g, (c) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" }[c]));
  return esc.replace(/\*\*(.+?)\*\*/g, "<b>$1</b>");
}

function speak(text, lang = "en-GB") {
  if (!("speechSynthesis" in window) || !text) return;
  const say = () => {
    const u = new SpeechSynthesisUtterance(text.replace(/\(.*?\)/g, ""));
    u.lang = lang;
    u.rate = 0.9;
    const voices = speechSynthesis.getVoices();
    const prefix = lang.split("-")[0];
    u.voice = voices.find(v => v.lang === lang)
           || voices.find(v => v.lang.startsWith(prefix))
           || null;
    speechSynthesis.speak(u);
  };
  if (speechSynthesis.speaking || speechSynthesis.pending) {
    speechSynthesis.cancel();
    setTimeout(say, 150);
  } else {
    say();
  }
}

function goHome() {
  show("setup");
  if (state.activeTab === "topics") loadTopics();
  else if (state.activeTab === "pinned") loadPinned();
  else loadLessons();
}

// ---------- Stats ----------

async function openStats() {
  try {
    const data = await api("/api/stats");
    renderStats(data);
    show("stats");
  } catch (err) {
    alert(err.message);
  }
}

function renderStats(data) {
  const s = data.summary;
  const hasPracticed = s.totalPracticed > 0;
  $("stats-empty").hidden = hasPracticed;
  $("stats-summary").hidden = !hasPracticed;

  if (!hasPracticed) return;

  const pct = Math.round(s.accuracy * 100);
  $("st-practiced").textContent = s.totalPracticed;
  $("st-accuracy").textContent = pct + "%";
  $("st-correct").textContent = s.totalCorrect;
  $("st-wrong").textContent = s.totalWrong;

  renderRichList("list-hard",      "panel-hard",      data.hard);
  renderRichList("list-declining", "panel-declining", data.declining);
  renderStatList("list-improving", "panel-improving", data.improving);
  renderStatList("list-easy",      "panel-easy",      data.easy);
}

function cardPct(item) {
  const total = item.correct + item.wrong;
  return total ? Math.round(item.correct / total * 100) : 0;
}

function historyDotsHtml(history) {
  if (!history || !history.length) return "";
  return history.map(ok =>
    `<span class="dot ${ok ? "dot-ok" : "dot-bad"}"></span>`
  ).join("");
}

function renderRichList(listId, panelId, items) {
  const panel = $(panelId);
  if (!items || !items.length) { panel.hidden = true; return; }
  panel.hidden = false;
  const list = $(listId);
  list.innerHTML = "";
  for (const item of items) {
    const pct = cardPct(item);
    const cls = pct >= 70 ? "ok" : pct >= 40 ? "warn" : "bad";
    const total = item.correct + item.wrong;
    const li = document.createElement("li");
    li.className = "stat-rich-item";
    li.innerHTML = `
      <div class="sri-main">
        <div class="sri-word">
          <b class="sri-en"></b>
          <span class="sri-tr muted"></span>
        </div>
        <div class="sri-ru muted"></div>
        <div class="sri-history"></div>
      </div>
      <div class="sri-score">
        <span class="stat-pct"></span>
        <span class="sri-counts muted"></span>
      </div>`;
    li.querySelector(".sri-en").textContent = item.english;
    li.querySelector(".sri-tr").textContent = item.transcription ? " " + item.transcription : "";
    li.querySelector(".sri-ru").textContent = item.russian;
    li.querySelector(".sri-history").innerHTML = historyDotsHtml(item.history);
    const badge = li.querySelector(".stat-pct");
    badge.textContent = pct + "%";
    badge.className = "stat-pct " + cls;
    li.querySelector(".sri-counts").textContent = `${item.correct} / ${total}`;
    list.appendChild(li);
  }
}

function renderStatList(listId, panelId, items) {
  const panel = $(panelId);
  if (!items || !items.length) { panel.hidden = true; return; }
  panel.hidden = false;
  const list = $(listId);
  list.innerHTML = "";
  for (const item of items) {
    const pct = cardPct(item);
    const cls = pct >= 70 ? "ok" : pct >= 40 ? "warn" : "bad";
    const li = document.createElement("li");
    li.innerHTML = "<div><b></b><span class='muted'></span></div><div class='sri-right'><span class='stat-pct'></span><span class='sri-history'></span></div>";
    li.querySelector("b").textContent = item.english;
    li.querySelector("span.muted").textContent = " — " + item.russian;
    li.querySelector(".sri-history").innerHTML = historyDotsHtml(item.history);
    const badge = li.querySelector(".stat-pct");
    badge.textContent = pct + "%";
    badge.className = "stat-pct " + cls;
    list.appendChild(li);
  }
}

// ---------- Events ----------

bindChoice("mode", "mode");
bindChoice("count", "count", Number);
bindChoice("lessons", "lesson");
bindChoice("topics", "topic");
$("tab-bar").addEventListener("click", (e) => {
  const btn = e.target.closest(".tab");
  if (btn) activateTab(btn.dataset.tab);
});
$("include-learned").addEventListener("change", (e) => { state.settings.all = e.target.checked; saveSettings(); });
$("start").addEventListener("click", () => startSession());

$("answer-form").addEventListener("submit", (e) => {
  e.preventDefault();
  const v = $("answer").value.trim();
  if (v === "?") { $("answer").value = ""; return showHint(); }
  if (v) submit(v);
});
$("answer").addEventListener("keydown", (e) => {
  if (e.key === "Enter" && e.shiftKey) { e.preventDefault(); e.stopPropagation(); submit(""); }
});
$("btn-hint").addEventListener("click", showHint);
$("btn-skip").addEventListener("click", () => submit(""));
$("btn-next").addEventListener("click", next);
$("btn-override").addEventListener("click", override);
$("q-speak").addEventListener("click", () => {
  const q = state.current;
  speak(q.prompt, q.dir === "en-ru" ? "en-GB" : "ru-RU");
});
$("fb-speak").addEventListener("click", () => {
  if (!state.lastResult) return;
  const r = state.lastResult;
  if (state.current.dir === "ru-en") speak(r.english, "en-GB");
  else speak(r.russian, "ru-RU");
});
$("btn-pin").addEventListener("click", async () => {
  const cardId = Number($("btn-pin").dataset.cardId);
  if (!cardId) return;
  const willPin = !pinnedSet.has(cardId);
  try {
    await api("/api/pin", { id: cardId, pin: willPin });
    if (willPin) pinnedSet.add(cardId); else pinnedSet.delete(cardId);
    $("btn-pin-text").textContent = willPin ? "Из повтора" : "В повтор";
    $("btn-pin-icon").style.fill = willPin ? "currentColor" : "none";
  } catch (err) {
    console.error("pin error:", err);
  }
});
$("quit").addEventListener("click", () => (state.pos > 0 ? finish() : goHome()));
$("btn-new").addEventListener("click", goHome);
$("btn-retry-missed").addEventListener("click", retryMissed);
$("logo").addEventListener("click", (e) => { e.preventDefault(); goHome(); });
$("open-stats").addEventListener("click", openStats);
$("stats-back").addEventListener("click", goHome);

document.addEventListener("keydown", (e) => {
  if ($("screen-game").hidden) return;
  if (e.key === "Escape") { e.preventDefault(); $("quit").click(); }
  if (e.key === "Enter" && state.answered && document.activeElement !== $("btn-override")) {
    e.preventDefault();
    next();
  }
});

// Chrome loads voices asynchronously; trigger the load early.
if ("speechSynthesis" in window) {
  speechSynthesis.getVoices();
  speechSynthesis.addEventListener("voiceschanged", () => speechSynthesis.getVoices());
}

// Pre-load pinned IDs so pin buttons show correct state immediately.
api("/api/pinned").then(d => (d.ids || []).forEach(id => pinnedSet.add(id))).catch(() => {});

loadSettings();
if (state.activeTab === "topics") loadTopics();
else if (state.activeTab === "pinned") loadPinned();
else loadLessons();
