/*
 * A tiny UMD charting library standing in for something like Chart.js. It knows
 * nothing about pogo. Sparkline.active counts live instances so tests can check that
 * the Go wrapper destroys what it creates.
 *
 *   const chart = new Sparkline(el, { data: [1, 2, 3], onPick: ({ index, value }) => {} });
 *   chart.setData([4, 5, 6]);
 *   chart.destroy();
 */
(function (global) {
  "use strict";
  var NS = "http://www.w3.org/2000/svg";
  var W = 320, H = 80, PAD = 8;

  function Sparkline(el, opts) {
    this.opts = opts || {};
    this.svg = document.createElementNS(NS, "svg");
    this.svg.setAttribute("viewBox", "0 0 " + W + " " + H);
    this.svg.setAttribute("class", "sparkline-svg");
    el.appendChild(this.svg);
    this.setData(this.opts.data || []);
    Sparkline.active++;
  }

  Sparkline.active = 0;

  Sparkline.prototype.setData = function (data) {
    this.data = Array.prototype.slice.call(data);
    this.render();
  };

  Sparkline.prototype.render = function () {
    var svg = this.svg, data = this.data, onPick = this.opts.onPick;
    while (svg.firstChild) svg.removeChild(svg.firstChild);
    if (!data.length) return;
    var max = Math.max.apply(null, data), min = Math.min.apply(null, data);
    var span = max - min || 1;
    var step = data.length > 1 ? (W - 2 * PAD) / (data.length - 1) : 0;
    data.forEach(function (v, i) {
      var dot = document.createElementNS(NS, "circle");
      dot.setAttribute("cx", PAD + i * step);
      dot.setAttribute("cy", H - PAD - ((v - min) / span) * (H - 2 * PAD));
      dot.setAttribute("r", 5);
      dot.setAttribute("class", "sparkline-dot");
      dot.setAttribute("data-index", i);
      dot.addEventListener("click", function () {
        if (onPick) onPick({ index: i, value: data[i] });
      });
      svg.appendChild(dot);
    });
  };

  Sparkline.prototype.destroy = function () {
    this.svg.remove();
    Sparkline.active--;
  };

  global.Sparkline = Sparkline;
})(globalThis);
