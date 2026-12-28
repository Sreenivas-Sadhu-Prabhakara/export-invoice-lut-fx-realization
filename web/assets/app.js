/* Export Invoice LUT & FX Realisation Tracker — the local interface.
 *
 * Every rule lives in the Go package behind /api. This file sends what was
 * typed, exactly as typed, and draws the answers; it works nothing out itself,
 * so there is no second copy of a period or a rounding rule to drift.
 *
 * Everything is built with createElement and textContent, never innerHTML:
 * buyer names and references are whatever the user typed. */
(function () {
  "use strict";

  function el(tag, className, text) {
    var node = document.createElement(tag);
    if (className) node.className = className;
    if (text !== undefined && text !== null) node.textContent = String(text);
    return node;
  }
  function clear(node) { while (node.firstChild) node.removeChild(node.firstChild); }
  function byId(id) { return document.getElementById(id); }

  function flash(message, level, list) {
    var box = byId("flash");
    clear(box);
    box.appendChild(el("span", null, message));
    if (list && list.length) {
      var ul = el("ul", "changes");
      list.forEach(function (c) { ul.appendChild(el("li", null, c)); });
      box.appendChild(ul);
    }
    if (level) box.setAttribute("data-level", level); else box.removeAttribute("data-level");
    box.hidden = !message;
  }
  function fail(err) { flash(err && err.message ? err.message : String(err), "bad"); window.scrollTo(0, 0); }

  function api(method, path, body) {
    var options = { method: method, headers: {} };
    if (body !== undefined) {
      options.headers["Content-Type"] = "application/json";
      options.body = JSON.stringify(body);
    }
    return fetch(path, options).then(function (response) {
      return response.json().then(function (payload) {
        if (!response.ok) throw new Error((payload && payload.error) || ("the tool returned " + response.status));
        return payload;
      }, function () { throw new Error("the tool returned " + response.status + " with no readable answer"); });
    });
  }

  var state = null;
  var editing = { inv: 0, rc: 0, rt: 0, lt: 0 };
  var pending = {};
  var voidTarget = 0;

  /* ---------- tabs ---------- */
  var tabs = Array.prototype.slice.call(document.querySelectorAll("[data-tab]"));
  function show(name) {
    tabs.forEach(function (b) {
      var on = b.getAttribute("data-tab") === name;
      b.setAttribute("aria-pressed", on ? "true" : "false");
      byId("panel-" + b.getAttribute("data-tab")).hidden = !on;
    });
  }
  tabs.forEach(function (b) { b.addEventListener("click", function () { show(b.getAttribute("data-tab")); }); });

  /* ---------- loading ---------- */
  function asOfQuery() {
    var v = byId("asof").value;
    return v ? "?asOf=" + encodeURIComponent(v) : "";
  }
  function load() {
    return api("GET", "api/state").then(function (s) {
      state = s;
      renderState();
      return refreshBoard();
    }).catch(fail);
  }
  function refreshBoard() {
    byId("csv-link").setAttribute("href", "api/board.csv" + asOfQuery());
    return api("GET", "api/board" + asOfQuery()).then(renderBoard).catch(fail);
  }
  byId("asof").addEventListener("change", refreshBoard);

  /* ---------- board ---------- */
  function chip(level, words) {
    words = words || { red: "act now", amber: "watch", green: "open, in time", done: "realised" };
    return el("span", "chip " + level, words[level] || level);
  }
  function dlRow(dl, k, v, sub) {
    if (v === undefined || v === null || v === "") return;
    var wrap = el("div", "kv");
    wrap.appendChild(el("dt", null, k));
    var dd = el("dd", null, v);
    if (sub) dd.appendChild(el("span", "sub2", sub));
    wrap.appendChild(dd);
    dl.appendChild(wrap);
  }

  function renderBoard(b) {
    byId("board-asof").textContent = "as of " + b.asOf;
    var lut = byId("lut-status");
    clear(lut);
    lut.className = "lutbox " + b.lut.level;
    lut.appendChild(chip(b.lut.level, { red: "no LUT cover", amber: "LUT: check", green: "LUT covers this date" }));
    lut.appendChild(el("p", "lut-text", b.lut.text));
    b.lut.notes.forEach(function (n) { lut.appendChild(el("p", "lut-note", n)); });
    lut.appendChild(el("p", "rule", b.lut.rule));

    var counts = byId("counts");
    clear(counts);
    [["red", "act now"], ["amber", "watch"], ["green", "open, in time"], ["done", "realised"]].forEach(function (c) {
      var box = el("div", "c " + c[0]);
      box.appendChild(el("div", "n", b.counts[c[0]]));
      box.appendChild(el("div", "l", c[1]));
      counts.appendChild(box);
    });

    var empty = byId("board-empty");
    empty.hidden = !b.empty;
    empty.textContent = b.empty || "";

    var rows = byId("rows");
    clear(rows);
    b.rows.forEach(function (r) {
      var card = el("article", "inv " + r.level);
      var head = el("div", "inv-head");
      head.appendChild(chip(r.level));
      head.appendChild(el("strong", "inv-no", r.number));
      head.appendChild(el("span", "inv-buyer", r.buyer));
      head.appendChild(el("span", "inv-amt", r.amount));
      card.appendChild(head);
      if (r.flags.length) {
        var ul = el("ul", "flags");
        r.flags.forEach(function (f) {
          var li = el("li", f.level);
          li.appendChild(el("span", "flag-text", f.text));
          li.appendChild(el("span", "rule", f.rule));
          ul.appendChild(li);
        });
        card.appendChild(ul);
      }
      var dl = el("dl", "kvs");
      dlRow(dl, "Invoice date", r.date, r.supply + (r.route === "lut" ? " · under LUT" : " · IGST paid"));
      dlRow(dl, "Realised", r.realised, r.receipts.join(" · "));
      dlRow(dl, "Outstanding", r.outstanding, r.expectedDate ? "expected by " + r.expectedDate : "");
      dlRow(dl, "FEMA due", r.femaDue || "not known yet", r.femaBasis + (r.femaPeriod ? " + " + r.femaPeriod : "") +
        (r.daysToDue !== null && r.outstandingMinor > 0 ? " · " + (r.daysToDue >= 0 ? r.daysToDue + " days left" : (-r.daysToDue) + " days past") : ""));
      dlRow(dl, "GST clock (rule 96A)", r.gstClock);
      if (r.route === "lut") dlRow(dl, "LUT", r.lut || "none on record covers the invoice date");
      dlRow(dl, "Booked in rupees", r.bookedINR || "not computed", r.bookRate || "no rate logged");
      dlRow(dl, "Rupees received", r.realisedINR, r.fxDiff ? "FX difference against booking: " + r.fxDiff : "");
      dlRow(dl, "Outstanding in rupees, estimate", r.estimateINR || (r.outstandingMinor > 0 ? "not computed" : ""), r.outstandingMinor > 0 ? r.estimateRate : "");
      card.appendChild(dl);
      rows.appendChild(card);
    });

    var ex = byId("exposure");
    clear(ex);
    if (!b.exposure.length) ex.appendChild(el("p", "empty", "No invoices, so no currency totals."));
    b.exposure.forEach(function (x) {
      var card = el("article", "cur");
      card.appendChild(el("h4", null, x.currency + " · " + x.invoices + (x.invoices === 1 ? " invoice" : " invoices")));
      var dl = el("dl", "kvs");
      dlRow(dl, "Invoiced", x.invoiced);
      dlRow(dl, "Realised", x.realised);
      dlRow(dl, "Outstanding", x.outstanding);
      dlRow(dl, "Of which past FEMA due", x.overdue);
      dlRow(dl, "Received, not applied", x.unallocated);
      dlRow(dl, "Outstanding in rupees, estimate", x.estimateINR);
      card.appendChild(dl);
      ex.appendChild(card);
    });

    var un = byId("unallocated");
    clear(un);
    if (b.unallocated.length) {
      var box = el("div", "note");
      box.appendChild(el("p", null, "Money received but not applied to an invoice. Until you apply it, the invoices it pays still read unrealised:"));
      var ul = el("ul");
      b.unallocated.forEach(function (u) { ul.appendChild(el("li", null, u.ref + " of " + u.date + ": " + u.amount + " (entry " + u.seq + ")")); });
      box.appendChild(ul);
      un.appendChild(box);
    }
  }
  byId("print-btn").addEventListener("click", function () { show("board"); window.print(); });

  /* ---------- state: selects, lists, log, rules ---------- */
  function fillCurrencies(id, keep) {
    var sel = byId(id), was = keep !== undefined ? keep : sel.value;
    clear(sel);
    var first = el("option", null, "Choose…");
    first.value = "";
    sel.appendChild(first);
    state.currencies.forEach(function (c) {
      if (id === "rt-currency" && c === "INR") return;
      var o = el("option", null, c);
      o.value = c;
      sel.appendChild(o);
    });
    sel.value = was || "";
  }

  function renderState() {
    byId("data-file").textContent = state.dataFile;
    byId("data-path").textContent = state.dataFile;
    byId("today-text").textContent = state.today;
    ["inv-currency", "rc-currency", "rt-currency"].forEach(function (id) { fillCurrencies(id); });
    renderAllocOptions();
    renderLists();
    renderLog();
    renderRules();
  }

  function liveOf(kind) {
    return state.entries.filter(function (v) { return v.live && v.entry.kind === kind; });
  }

  function entryCard(v, actions) {
    var card = el("article", "entry" + (v.live ? "" : " dead"));
    var head = el("div", "entry-head");
    head.appendChild(el("span", "seq", "#" + v.entry.seq));
    head.appendChild(el("span", "kind", v.entry.kind));
    head.appendChild(el("span", "status " + (v.live ? "live" : "gone"), v.status));
    card.appendChild(head);
    card.appendChild(el("p", "summary", v.summary));
    var meta = "recorded " + v.entry.recordedAt.replace("T", " ");
    if (v.entry.supersedes) meta += " · corrects entry " + v.entry.supersedes;
    card.appendChild(el("p", "meta", meta));
    if (v.entry.note) card.appendChild(el("p", "reason", "Reason: " + v.entry.note));
    if (actions && v.live && v.entry.kind !== "void" && v.entry.kind !== "settings") {
      var row = el("div", "acts");
      var fix = el("button", null, "Correct");
      fix.type = "button";
      fix.setAttribute("aria-label", "Correct entry " + v.entry.seq);
      fix.addEventListener("click", function () { startCorrect(v); });
      var kill = el("button", "danger", "Void");
      kill.type = "button";
      kill.setAttribute("aria-label", "Void entry " + v.entry.seq);
      kill.addEventListener("click", function () { startVoid(v); });
      row.appendChild(fix);
      row.appendChild(kill);
      card.appendChild(row);
    }
    return card;
  }

  function renderLists() {
    [["rates-list", "rate", "No rates logged. Without one, no rupee value is computed for a foreign-currency invoice."],
     ["luts-list", "lut", "No LUT recorded."]].forEach(function (x) {
      var box = byId(x[0]);
      clear(box);
      var items = liveOf(x[1]);
      if (!items.length) box.appendChild(el("p", "empty", x[2]));
      items.forEach(function (v) { box.appendChild(entryCard(v, true)); });
    });
  }

  function renderLog() {
    var box = byId("log-list");
    clear(box);
    if (!state.entries.length) box.appendChild(el("p", "empty", "The log is empty. Start with your LUT, a rate and an invoice."));
    state.entries.forEach(function (v) { box.appendChild(entryCard(v, true)); });
  }

  var PARAMS = ["femaRegimeStart", "servicesFemaFrom", "femaMonths", "femaMonthsINR", "cautionMonths", "goodsExportMonths",
    "servicesMonths", "graceDays", "dueSoonDays", "staleRateDays", "lutRenewDays"];
  function fillParams(p) {
    PARAMS.forEach(function (k) { byId("st-" + k).value = p[k]; });
  }
  function renderRules() {
    var box = byId("sources");
    clear(box);
    state.sources.forEach(function (s) {
      var card = el("article", "src");
      var head = el("div", "src-head");
      head.appendChild(el("span", "basis " + (s.status === "convention" ? "convention" : "statute"), s.status === "convention" ? "tool convention" : "sourced"));
      head.appendChild(el("strong", null, s.rule));
      card.appendChild(head);
      var fig = s.figure;
      if (s.param) {
        var now = state.params[s.param], def = state.defaults[s.param];
        fig += " · in force here: " + now + (String(now) !== String(def) ? " (CHANGED from the sourced " + def + ": check current rules)" : "");
      }
      card.appendChild(el("p", null, fig));
      if (s.url) {
        var p = el("p", "meta");
        var a = el("a", null, s.url);
        a.href = s.url;
        a.rel = "noopener noreferrer";
        p.appendChild(a);
        p.appendChild(document.createTextNode(" · read " + s.checked));
        card.appendChild(p);
      }
      box.appendChild(card);
    });
    fillParams(state.params);
  }

  /* ---------- allocation lines ---------- */
  var allocBox = byId("rc-allocs");
  function allocRow(invoice, amount) {
    var n = allocBox.children.length + 1;
    var row = el("div", "alloc row2");
    var f1 = el("div", "field"), f2 = el("div", "field");
    var l1 = el("label", null, "Invoice " + n), l2 = el("label", null, "Amount applied " + n);
    var sel = el("select", "alloc-inv"), amt = el("input", "alloc-amt");
    sel.id = "rc-alloc-inv-" + n; l1.htmlFor = sel.id;
    amt.id = "rc-alloc-amt-" + n; l2.htmlFor = amt.id;
    amt.type = "text"; amt.inputMode = "decimal"; amt.autocomplete = "off";
    amt.value = amount || "";
    f1.appendChild(l1); f1.appendChild(sel); f2.appendChild(l2); f2.appendChild(amt);
    row.appendChild(f1); row.appendChild(f2);
    allocBox.appendChild(row);
    fillAllocSelect(sel, invoice || "");
  }
  function fillAllocSelect(sel, keep) {
    var cur = byId("rc-currency").value;
    clear(sel);
    var first = el("option", null, cur ? "Choose an invoice in " + cur + "…" : "Choose the currency first");
    first.value = "";
    sel.appendChild(first);
    (state ? state.invoices : []).forEach(function (i) {
      if (i.currency !== cur) return;
      var o = el("option", null, i.label);
      o.value = i.number;
      sel.appendChild(o);
    });
    sel.value = keep;
    if (sel.value !== keep) sel.value = "";
  }
  function renderAllocOptions() {
    Array.prototype.forEach.call(allocBox.querySelectorAll("select"), function (s) { fillAllocSelect(s, s.value); });
  }
  function resetAllocs(list) {
    clear(allocBox);
    (list && list.length ? list : [{}]).forEach(function (a) { allocRow(a.invoice, a.amount); });
  }
  byId("rc-add-alloc").addEventListener("click", function () { allocRow(); });
  // A different currency means different invoices: the old picks no longer apply.
  byId("rc-currency").addEventListener("change", function () {
    resetAllocs();
    byId("rc-inr-field").hidden = byId("rc-currency").value === "INR";
  });
  byId("inv-supply").addEventListener("change", function () {
    var goods = byId("inv-supply").value === "goods";
    byId("inv-ship-field").hidden = !goods;
    if (!goods) byId("inv-ship").value = "";
  });
  byId("inv-currency").addEventListener("change", function () {
    var c = byId("inv-currency").value;
    byId("inv-amount-hint").textContent = c ? "in " + c : "in the invoice currency";
    byId("inv-settled").disabled = c === "INR";
    if (c === "INR") byId("inv-settled").checked = false;
  });

  /* ---------- building entries from forms ---------- */
  function v(id) { return byId(id).value; }
  var builders = {
    inv: function () {
      return { kind: "invoice", invoice: { number: v("inv-number"), date: v("inv-date"), supply: v("inv-supply"), shipDate: v("inv-ship"),
        buyer: v("inv-buyer"), currency: v("inv-currency"), amount: v("inv-amount"), settledINR: byId("inv-settled").checked,
        route: v("inv-route"), expectedDate: v("inv-expected"), extendedTo: v("inv-extended"),
        bankMonths: v("inv-bankmonths") === "" ? 0 : Number(v("inv-bankmonths")) } };
    },
    rc: function () {
      var allocs = Array.prototype.map.call(allocBox.children, function (row) {
        return { invoice: row.querySelector("select").value, amount: row.querySelector("input").value };
      });
      return { kind: "receipt", receipt: { ref: v("rc-ref"), date: v("rc-date"), currency: v("rc-currency"), amount: v("rc-amount"),
        inrCredited: v("rc-inr"), remitter: v("rc-remitter"), allocations: allocs } };
    },
    rt: function () {
      return { kind: "rate", rate: { date: v("rt-date"), currency: v("rt-currency"), rate: v("rt-rate"), per: Number(v("rt-per")), source: v("rt-source") } };
    },
    lt: function () {
      return { kind: "lut", lut: { fy: v("lt-fy"), arn: v("lt-arn"), filedOn: v("lt-filed") } };
    }
  };
  var fillers = {
    inv: function (f) {
      var i = f.invoice;
      byId("inv-number").value = i.number; byId("inv-date").value = i.date; byId("inv-supply").value = i.supply;
      byId("inv-ship").value = i.shipDate; byId("inv-buyer").value = i.buyer; byId("inv-currency").value = i.currency;
      byId("inv-amount").value = i.amount; byId("inv-settled").checked = i.settledINR; byId("inv-route").value = i.route;
      byId("inv-expected").value = i.expectedDate; byId("inv-extended").value = i.extendedTo;
      byId("inv-bankmonths").value = i.bankMonths || "";
      byId("inv-ship-field").hidden = i.supply !== "goods";
    },
    rc: function (f) {
      var r = f.receipt;
      byId("rc-ref").value = r.ref; byId("rc-date").value = r.date; byId("rc-currency").value = r.currency;
      byId("rc-amount").value = r.amount; byId("rc-inr").value = r.inrCredited; byId("rc-remitter").value = r.remitter;
      byId("rc-inr-field").hidden = r.currency === "INR";
      resetAllocs(r.allocations);
    },
    rt: function (f) {
      var r = f.rate;
      byId("rt-date").value = r.date; byId("rt-currency").value = r.currency; byId("rt-rate").value = r.rate;
      byId("rt-per").value = String(r.per); byId("rt-source").value = r.source;
    },
    lt: function (f) {
      byId("lt-fy").value = f.lut.fy; byId("lt-arn").value = f.lut.arn; byId("lt-filed").value = f.lut.filedOn;
    }
  };
  var tabOf = { invoice: ["inv", "invoice"], receipt: ["rc", "receipt"], rate: ["rt", "rates"], lut: ["lt", "lut"] };
  var submitWords = { inv: "Record invoice", rc: "Record receipt", rt: "Log rate", lt: "Record LUT" };

  function setEditing(prefix, view) {
    editing[prefix] = view ? view.entry.seq : 0;
    delete pending[prefix];
    clear(byId(prefix + "-preview"));
    var banner = byId(prefix + "-correcting");
    banner.hidden = !view;
    banner.textContent = view ? "Correcting entry #" + view.entry.seq + ": " + view.summary + ". The original stays in the log, marked as superseded." : "";
    byId(prefix + "-note-field").hidden = !view;
    byId(prefix + "-note").value = "";
    document.querySelector('[data-cancel="' + prefix + '"]').hidden = !view;
    byId(prefix + "-submit").textContent = view ? "Check this correction" : submitWords[prefix];
  }

  function startCorrect(view) {
    var t = tabOf[view.entry.kind];
    if (!t) return;
    setEditing(t[0], view);
    fillers[t[0]](view.form);
    show(t[1]);
    byId(t[0] + "-note").focus();
  }

  function resetForm(prefix) {
    byId(prefix + "-form").reset();
    setEditing(prefix, null);
    if (prefix === "rc") { resetAllocs(); byId("rc-inr-field").hidden = false; }
    if (prefix === "inv") byId("inv-ship-field").hidden = false;
  }

  function showPreview(box, changes, intro) {
    clear(box);
    var note = el("div", "note preview");
    note.appendChild(el("p", null, intro));
    var ul = el("ul");
    (changes.length ? changes : ["No invoice on the board changes."]).forEach(function (c) { ul.appendChild(el("li", null, c)); });
    note.appendChild(ul);
    box.appendChild(note);
  }

  Object.keys(builders).forEach(function (prefix) {
    byId(prefix + "-form").addEventListener("submit", function (ev) {
      ev.preventDefault();
      var body = builders[prefix]();
      if (editing[prefix]) {
        body.supersedes = editing[prefix];
        body.note = v(prefix + "-note");
        var key = JSON.stringify(body);
        if (pending[prefix] !== key) {
          api("POST", "api/entry?preview=1", body).then(function (res) {
            pending[prefix] = key;
            showPreview(byId(prefix + "-preview"), res.changes, "Saving this correction changes, as of today:");
            byId(prefix + "-submit").textContent = "Save correction";
          }).catch(fail);
          return;
        }
      }
      api("POST", "api/entry", body).then(function (res) {
        flash("Saved as entry #" + res.entry.seq + ".", "ok", res.changes);
        resetForm(prefix);
        return load();
      }).catch(fail);
    });
    // Anything typed after a preview makes the preview stale: check again.
    byId(prefix + "-form").addEventListener("input", function () {
      if (editing[prefix] && pending[prefix]) {
        delete pending[prefix];
        clear(byId(prefix + "-preview"));
        byId(prefix + "-submit").textContent = "Check this correction";
      }
    });
    document.querySelector('[data-cancel="' + prefix + '"]').addEventListener("click", function () { resetForm(prefix); });
  });

  /* ---------- void ---------- */
  function startVoid(view) {
    voidTarget = view.entry.seq;
    delete pending.void;
    byId("void-what").textContent = "Void entry #" + view.entry.seq + ": " + view.summary;
    byId("void-note").value = "";
    clear(byId("void-preview"));
    byId("void-go").textContent = "Check this void";
    byId("void-box").hidden = false;
    show("log");
    byId("void-note").focus();
  }
  byId("void-cancel").addEventListener("click", function () { byId("void-box").hidden = true; voidTarget = 0; });
  byId("void-note").addEventListener("input", function () { delete pending.void; byId("void-go").textContent = "Check this void"; clear(byId("void-preview")); });
  byId("void-go").addEventListener("click", function () {
    var body = { kind: "void", note: v("void-note"), void: { target: voidTarget } };
    var key = JSON.stringify(body);
    if (pending.void !== key) {
      api("POST", "api/entry?preview=1", body).then(function (res) {
        pending.void = key;
        showPreview(byId("void-preview"), res.changes, "Voiding it changes, as of today:");
        byId("void-go").textContent = "Void it";
      }).catch(fail);
      return;
    }
    api("POST", "api/entry", body).then(function (res) {
      flash("Entry #" + voidTarget + " voided by entry #" + res.entry.seq + ".", "ok", res.changes);
      byId("void-box").hidden = true;
      voidTarget = 0;
      return load();
    }).catch(fail);
  });

  /* ---------- settings ---------- */
  byId("st-defaults").addEventListener("click", function () { fillParams(state.defaults); });
  byId("st-form").addEventListener("input", function () { delete pending.st; clear(byId("st-preview")); });
  byId("st-form").addEventListener("submit", function (ev) {
    ev.preventDefault();
    var p = {};
    PARAMS.forEach(function (k) {
      var raw = v("st-" + k);
      p[k] = /Start|From/.test(k) ? raw : (raw === "" ? 0 : Number(raw));
    });
    var body = { kind: "settings", settings: p };
    var key = JSON.stringify(body);
    if (pending.st !== key) {
      api("POST", "api/entry?preview=1", body).then(function (res) {
        pending.st = key;
        showPreview(byId("st-preview"), res.changes, "Saving these periods changes, as of today (press save again to confirm):");
      }).catch(fail);
      return;
    }
    api("POST", "api/entry", body).then(function (res) {
      flash("Periods saved as entry #" + res.entry.seq + ".", "ok", res.changes);
      delete pending.st;
      clear(byId("st-preview"));
      return load();
    }).catch(fail);
  });

  resetAllocs();
  load();
})();
