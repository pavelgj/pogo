/*
 * Stands in for a third-party UMD charting library (think Chart.js) so the demo has
 * no network dependency. It knows nothing about pogo: it exposes a global constructor,
 * owns the DOM inside the element it is given and reports clicks through a callback.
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
  }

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
    var pts = data.map(function (v, i) {
      return [PAD + i * step, H - PAD - ((v - min) / span) * (H - 2 * PAD)];
    });
    var line = document.createElementNS(NS, "polyline");
    line.setAttribute("points", pts.map(function (p) { return p.join(","); }).join(" "));
    line.setAttribute("class", "sparkline-line");
    svg.appendChild(line);
    pts.forEach(function (p, i) {
      var dot = document.createElementNS(NS, "circle");
      dot.setAttribute("cx", p[0]);
      dot.setAttribute("cy", p[1]);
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
  };

  global.Sparkline = Sparkline;
})(globalThis);
