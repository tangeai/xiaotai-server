// Original rectangles served only by the browser test HTTP fixture.
module.exports = function abstractGeo() {
  const names = Object.keys(require('../src/pages/overview/cities.json'));
  const features = names.map((name, i) => {
    const x = 96 + 6 * (i % 6),
      y = 15 + 4 * Math.floor(i / 6);
    return {
      type: 'Feature',
      properties: { name },
      geometry: {
        type: 'Polygon',
        coordinates: [
          [
            [x, y],
            [x + 5, y],
            [x + 5, y + 3],
            [x, y + 3],
            [x, y],
          ],
        ],
      },
    };
  });
  return { type: 'FeatureCollection', features };
};

// A regular grid and two parallel strokes in a blank strip, all in memory.
module.exports.city = function () {
  const cities = require('../src/pages/overview/cities.json');
  const labels = Object.entries(cities).flatMap(([province, points]) =>
    (province === '台湾省' ? [province] : Object.keys(points)).map((name) => ({ name, province })),
  );
  labels.unshift(
    ...labels.splice(
      labels.findIndex((p) => p.name === '深圳市'),
      1,
    ),
  );
  const features = labels.map((properties, i) => {
    const x = 96 + 1.75 * (i % 20),
      y = 15 + Math.floor(i / 20) * 1.2;
    return {
      type: 'Feature',
      properties,
      geometry: {
        type: 'MultiPolygon',
        coordinates: [
          [
            [
              [x, y],
              [x + 1.65, y],
              [x + 1.65, y + 1.1],
              [x, y + 1.1],
              [x, y],
            ],
          ],
        ],
      },
    };
  });
  for (const y of [37, 38])
    features.push({
      type: 'Feature',
      properties: { name: '境界线' },
      geometry: {
        type: 'MultiLineString',
        coordinates: [
          [
            [96, y],
            [114, y],
            [131, y],
          ],
        ],
      },
    });
  return { type: 'FeatureCollection', features };
};
