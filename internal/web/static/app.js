"use strict";

const $ = (id) => document.getElementById(id);

const pinnedSet = new Set(); // card IDs currently pinned

// ---------- Lessons cache ----------
// /api/lessons is called on home, cards setup, and both theory tabs.
// Cache it for the page session; invalidate after a card is learned.
let _lessonsCache = null;
async function fetchLessons() {
  if (!_lessonsCache) _lessonsCache = api("/api/lessons");
  return _lessonsCache;
}
function invalidateLessonsCache() { _lessonsCache = null; }

// ---------- Client-side answer check (mirrors internal/quiz/check.go) ----------

const _parens = /\([^)]*\)|\[[^\]]*\]/g;
const _possessive = /\b(my|his|her|its|our|their|one's|someone's)\b/g;

function _normalize(s, english) {
  s = s.toLowerCase();
  s = s.replace(/ё/g, "е");
  s = s.replace(/[''`]/g, "'");
  s = s.replace(_parens, " ");
  s = s.replace(/[^\p{L}\d'/]/gu, " ");
  s = s.replace(/\s+/g, " ").trim();
  if (english) {
    s = s.replace(/^to /, "");
    s = s.replace(_possessive, "your");
  }
  return s;
}

function _variants(answer, english) {
  const seen = new Set(), out = [];
  const add = (v) => { v = _normalize(v, english); if (v && !seen.has(v)) { seen.add(v); out.push(v); } };
  add(answer);
  const base = answer.replace(_parens, " ");
  for (const p of base.split(/[/,;]/)) add(p);
  return out;
}

function _levenshtein(a, b) {
  let prev = Array.from({length: b.length + 1}, (_, i) => i);
  for (let i = 1; i <= a.length; i++) {
    const cur = [i];
    for (let j = 1; j <= b.length; j++)
      cur[j] = Math.min(prev[j] + 1, cur[j-1] + 1, prev[j-1] + (a[i-1] === b[j-1] ? 0 : 1));
    prev = cur;
  }
  return prev[b.length];
}

function checkLocal(input, accepted, english) {
  const inp = _normalize(input, english);
  if (!inp) return "wrong";
  let best = "wrong";
  for (const a of accepted) {
    for (const v of _variants(a, english)) {
      if (inp === v) return "correct";
      const n = [...v].length;
      const allowed = n < 4 ? 0 : n < 8 ? 1 : 2;
      if (allowed > 0 && Math.abs([...inp].length - n) <= allowed &&
          _levenshtein([...inp], [...v]) <= allowed)
        best = "typo";
    }
  }
  return best;
}

// ---------- Markdown renderer ----------

function escHtml(s) {
  return s.replace(/&/g,"&amp;").replace(/</g,"&lt;").replace(/>/g,"&gt;");
}

function mdInline(s) {
  s = escHtml(s);
  s = s.replace(/\*\*(.+?)\*\*/g, "<strong>$1</strong>");
  s = s.replace(/(?<!\*)\*(?!\*)(.+?)(?<!\*)\*(?!\*)/g, "<em>$1</em>");
  s = s.replace(/`([^`]+)`/g, "<code>$1</code>");
  s = s.replace(/~~(.+?)~~/g, "<del>$1</del>");
  s = s.replace(/\[\[([^\]|]+)(?:\|([^\]]+))?\]\]/g, (_, ref, alias) => alias || ref);
  return s;
}

function renderMarkdown(src) {
  // Strip YAML frontmatter
  src = src.replace(/^---\n[\s\S]*?\n---\n/, "");
  const lines = src.split("\n");
  let out = "";
  let i = 0;

  const peek = () => i < lines.length ? lines[i] : null;

  while (i < lines.length) {
    const line = lines[i];

    // empty line
    if (!line.trim()) { i++; continue; }

    // fenced code block
    if (line.startsWith("```")) {
      let code = "";
      i++;
      while (i < lines.length && !lines[i].startsWith("```")) { code += lines[i] + "\n"; i++; }
      i++;
      out += `<pre><code>${escHtml(code.trimEnd())}</code></pre>`;
      continue;
    }

    // heading
    const hm = line.match(/^(#{1,6})\s+(.*)/);
    if (hm) {
      const lv = hm[1].length;
      out += `<h${lv}>${mdInline(hm[2])}</h${lv}>`;
      i++;
      continue;
    }

    // HR (but not YAML fence)
    if (line.match(/^-{3,}$/) || line.match(/^\*{3,}$/)) {
      out += "<hr>"; i++;
      continue;
    }

    // blockquote / callout
    if (line.startsWith(">")) {
      const qlines = [];
      while (i < lines.length && (lines[i].startsWith(">") || lines[i] === "")) {
        if (lines[i].startsWith(">")) qlines.push(lines[i].replace(/^>\s?/, ""));
        else if (qlines.length && qlines[qlines.length - 1] !== "") qlines.push("");
        i++;
      }
      const cm = qlines[0]?.match(/^\[!(\w+)\][-+]?\s*(.*)/);
      if (cm) {
        const type = cm[1].toLowerCase();
        const title = cm[2].trim();
        const body = qlines.slice(1).join("\n");
        out += `<div class="callout callout-${type}">${title ? `<div class="callout-title">${mdInline(title)}</div>` : ""}<div class="callout-body">${renderMarkdown(body)}</div></div>`;
      } else {
        out += `<blockquote>${renderMarkdown(qlines.join("\n"))}</blockquote>`;
      }
      continue;
    }

    // table (line starts with | and next non-empty line is separator)
    if (line.startsWith("|")) {
      const header = line.split("|").slice(1, -1).map(c => `<th>${mdInline(c.trim())}</th>`).join("");
      i++;
      if (i < lines.length && lines[i].match(/^\|[\s\-|:]+\|/)) i++; // skip separator
      let tbody = "";
      while (i < lines.length && lines[i].startsWith("|")) {
        const cells = lines[i].split("|").slice(1, -1).map(c => `<td>${mdInline(c.trim())}</td>`).join("");
        tbody += `<tr>${cells}</tr>`;
        i++;
      }
      out += `<div class="table-wrap"><table><thead><tr>${header}</tr></thead><tbody>${tbody}</tbody></table></div>`;
      continue;
    }

    // unordered list
    if (line.match(/^[-*+]\s/)) {
      let items = "";
      while (i < lines.length && lines[i].match(/^[-*+]\s/)) {
        items += `<li>${mdInline(lines[i].replace(/^[-*+]\s/, ""))}</li>`;
        i++;
      }
      out += `<ul>${items}</ul>`;
      continue;
    }

    // ordered list
    if (line.match(/^\d+\.\s/)) {
      let items = "";
      while (i < lines.length && lines[i].match(/^\d+\.\s/)) {
        items += `<li>${mdInline(lines[i].replace(/^\d+\.\s+/, ""))}</li>`;
        i++;
      }
      out += `<ol>${items}</ol>`;
      continue;
    }

    // paragraph
    let para = "";
    while (i < lines.length && lines[i].trim() &&
           !lines[i].match(/^#{1,6}\s/) && !lines[i].startsWith(">") &&
           !lines[i].startsWith("|") && !lines[i].match(/^[-*+]\s/) &&
           !lines[i].match(/^\d+\.\s/) && !lines[i].startsWith("```") &&
           !lines[i].match(/^-{3,}$/) && !lines[i].match(/^\*{3,}$/)) {
      para += (para ? " " : "") + lines[i].trim();
      i++;
    }
    if (para) out += `<p>${mdInline(para)}</p>`;
  }

  return out;
}

// ---------- Notes panel ----------

async function openNotes(id, title) {
  $("notes-title").textContent = title;
  $("notes-body").innerHTML = `<div class="notes-loading">Загрузка…</div>`;
  $("notes-overlay").hidden = false;
  $("notes-panel").hidden = false;
  document.body.classList.add("notes-open");
  try {
    const data = await api(`/api/notes?id=${id}`);
    if (!data.notes) {
      $("notes-body").innerHTML = `<p class="notes-empty">Теория для этого урока ещё не добавлена.</p>`;
    } else {
      $("notes-body").innerHTML = renderMarkdown(data.notes);
    }
  } catch (err) {
    $("notes-body").innerHTML = `<p class="notes-empty">Ошибка загрузки: ${escHtml(err.message)}</p>`;
  }
}

function closeNotes() {
  $("notes-panel").hidden = true;
  $("notes-overlay").hidden = true;
  document.body.classList.remove("notes-open");
}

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
  for (const s of ["home", "theory", "setup", "game", "results", "stats"]) $("screen-" + s).hidden = s !== name;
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
    if (saved.activeTab && saved.activeTab !== "theory") state.activeTab = saved.activeTab;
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
    const data = await fetchLessons();
    const withCards = data.lessons.filter((l) => l.total > 0);
    const lessons = [{ name: "", total: data.total, learned: withCards.reduce((a, l) => a + l.learned, 0) }, ...withCards];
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

function activateTheoryTab(tab) {
  state.theoryTab = tab;
  $("theory-tab-bar").querySelectorAll(".tab").forEach((b) =>
    b.classList.toggle("active", b.dataset.tab === tab));
  $("theory-notes-panel").hidden = tab !== "notes";
  $("theory-exercises-panel").hidden = tab !== "exercises";
  if (tab === "notes") loadTheoryList();
  else loadTheoryExercises();
}

async function loadTheoryList() {
  const box = $("theory-lessons");
  box.innerHTML = "";
  try {
    const data = await fetchLessons();
    const withNotes = data.lessons.filter((l) => l.hasNotes);
    if (withNotes.length === 0) {
      box.innerHTML = `<p class="pinned-empty">Теория ещё не добавлена</p>`;
      return;
    }
    for (const l of withNotes) {
      const card = document.createElement("div");
      card.className = "theory-card";
      card.innerHTML = `<div class="theory-card-title"></div>`;
      card.firstChild.textContent = l.name;
      card.addEventListener("click", () => openNotes(l.id, l.name));
      box.appendChild(card);
    }
  } catch (err) {
    box.innerHTML = `<p class="pinned-empty">${escHtml(err.message)}</p>`;
  }
}

async function loadTheoryExercises() {
  const box = $("theory-exercises");
  box.innerHTML = "";
  try {
    const data = await fetchLessons();
    const withEx = data.lessons.filter((l) => l.hasExercises);
    if (withEx.length === 0) {
      box.innerHTML = `<p class="pinned-empty">Упражнения ещё не добавлены</p>`;
      return;
    }
    for (const l of withEx) {
      const card = document.createElement("div");
      card.className = "theory-card";
      card.innerHTML = `<div class="theory-card-title"></div>`;
      card.firstChild.textContent = l.name;
      card.addEventListener("click", () => openExercises(l.id, l.name));
      box.appendChild(card);
    }
  } catch (err) {
    box.innerHTML = `<p class="pinned-empty">${escHtml(err.message)}</p>`;
  }
}

async function openExercises(id, title) {
  $("notes-title").textContent = title + " — упражнения";
  $("notes-body").innerHTML = `<div class="notes-loading">Загрузка…</div>`;
  $("notes-overlay").hidden = false;
  $("notes-panel").hidden = false;
  try {
    const data = await api(`/api/exercises?id=${id}`);
    $("notes-body").innerHTML = renderMarkdown(data.exercises || "_Упражнения не найдены_");
  } catch (err) {
    $("notes-body").innerHTML = `<p style="color:var(--bad)">${escHtml(err.message)}</p>`;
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
  // Show only the lesson number to avoid leaking vocabulary words from the topic name.
  const _lessonNum = (q.lesson || "").match(/^(\d+)\./);
  $("q-section").textContent = q.section || (_lessonNum ? "Ур.\u00A0" + _lessonNum[1] : q.lesson) || "";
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

function submit(answer) {
  if (state.answered) return;
  const q = state.current;
  state.answered = true;
  $("answer").disabled = true;

  // Check locally — instant, no network wait.
  const correctAnswer = q.dir === "ru-en" ? q.english : q.russian;
  const accepted = [correctAnswer];
  const english = q.dir === "ru-en";
  const verdict = checkLocal(answer, accepted, english);

  // Fire stats to server in background — don't await.
  api("/api/check", { id: q.id, dir: q.dir, answer }).catch(() => {});

  const r = {
    verdict,
    answer: correctAnswer,
    transcription: q.transcription || "",
    example: q.example || "",
    english: q.english,
    russian: q.russian,
  };
  state.lastResult = r;

  const ok = verdict !== "wrong";
  const kind = verdict === "correct" ? "ok" : verdict === "typo" ? "warn" : "bad";
  const titles = {
    ok: state.usedHint ? "Верно (с подсказкой)" : "Верно!",
    warn: "Почти — правильное написание:",
    bad: answer ? "Неверно — правильный ответ:" : "Правильный ответ:",
  };

  $("fb-title").textContent = titles[kind];
  $("fb-answer").textContent = r.answer;
  $("fb-transcription").textContent = r.transcription;
  $("fb-example").innerHTML = mdBold(r.example);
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
  show("home");
  loadHomeStats();
}

function goCards() {
  show("setup");
  activateTab(state.activeTab);
}

function goTheory() {
  show("theory");
  activateTheoryTab(state.theoryTab || "notes");
}

async function loadHomeStats() {
  try {
    const data = await fetchLessons();
    $("home-cards-count").textContent = data.total + " слов";
    const withNotes = (data.lessons || []).filter(l => l.hasNotes).length;
    $("home-theory-count").textContent = withNotes + " уроков";
  } catch {}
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
$("notes-close").addEventListener("click", closeNotes);
$("notes-overlay").addEventListener("click", closeNotes);
document.addEventListener("keydown", (e) => { if (e.key === "Escape") closeNotes(); });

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
$("nav-to-cards").addEventListener("click", goCards);
$("nav-to-theory").addEventListener("click", goTheory);
$("theory-tab-bar").addEventListener("click", (e) => {
  const btn = e.target.closest(".tab");
  if (btn) activateTheoryTab(btn.dataset.tab);
});
$("setup-back").addEventListener("click", goHome);
$("theory-back").addEventListener("click", goHome);
$("quit").addEventListener("click", () => (state.pos > 0 ? finish() : goCards()));
$("btn-new").addEventListener("click", goCards);
$("btn-retry-missed").addEventListener("click", retryMissed);
$("open-stats").addEventListener("click", openStats);
$("stats-back").addEventListener("click", goCards);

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
show("home");
loadHomeStats();
