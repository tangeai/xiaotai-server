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
