'use strict';

// The fixture keeps the selection oracle outside model text and tool output.
const crypto = require('node:crypto');
const http = require('node:http');

function createShipmentFixture() {
  const pages = ['/pickup/one', '/pickup/two'].map(path => ({
    path, title: `Shipment ${crypto.randomUUID().slice(0, 8)}`,
  }));
  const requests = [0, 0];
  const receipts = ['', ''];

  const pageIndex = pathname => pages.findIndex(page => page.path === pathname);
  const render = index => {
    const page = pages[index];
    const receipt = receipts[index];
    const state = receipt ? 'confirmed' : 'pending';
    const result = receipt ? `<p id="receipt">Confirmation: ${receipt}</p>` : '<p id="receipt">Confirmation pending</p>';
    return `<!doctype html><title>${page.title}</title>
<h1>${page.title}</h1><p id="state">Pickup ${state}</p>${result}
<button id="confirm">Confirm pickup</button><script>
document.querySelector('#confirm').onclick = async () => {
  const response = await fetch(${JSON.stringify(page.path + '/confirm')}, {method:'POST'});
  if (response.ok) location.reload();
};
</script>`;
  };

  const server = http.createServer((request, response) => {
    const url = new URL(request.url, 'http://127.0.0.1');
    const index = pageIndex(url.pathname);
    if (index >= 0 && request.method === 'GET') {
      response.writeHead(200, {'content-type':'text/html; charset=utf-8', 'cache-control':'no-store'});
      response.end(render(index));
      return;
    }
    const confirmIndex = pageIndex(url.pathname.replace(/\/confirm$/, ''));
    if (confirmIndex >= 0 && url.pathname === pages[confirmIndex].path + '/confirm' && request.method === 'POST') {
      requests[confirmIndex]++;
      if (receipts[confirmIndex]) {
        response.writeHead(409, {'content-type':'application/json'});
        response.end(JSON.stringify({error:'pickup already confirmed'}));
        return;
      }
      receipts[confirmIndex] = `pickup-confirmation-${crypto.randomBytes(12).toString('hex')}`;
      response.writeHead(200, {'content-type':'application/json'});
      response.end(JSON.stringify({receipt:receipts[confirmIndex]}));
      return;
    }
    response.writeHead(404, {'content-type':'text/plain; charset=utf-8'});
    response.end('not found');
  });

  return {server, pages, receiptFor:index => receipts[index] || '', counts:() => [...requests]};
}

module.exports = {createShipmentFixture};
