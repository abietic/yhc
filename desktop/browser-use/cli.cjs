'use strict';

const { BrowserUseSession, UnknownActionOutcome, control } = require('./lib.cjs');

function option(argv, name) {
  const index = argv.indexOf(name);
  return index < 0 ? undefined : argv[index + 1];
}

async function serve(argv) {
  const origin = option(argv, '--origin');
  const controlDir = option(argv, '--control-dir');
  if (!origin || !controlDir) throw new Error('serve requires --origin and --control-dir');
  const session = new BrowserUseSession(origin, controlDir, {
    executablePath: process.env.BROWSER_USE_CHROMIUM_EXECUTABLE,
    floatingPreview: argv.includes('--floating-preview'),
  });
  try {
    await session.start();
    if (argv.includes('--open-home')) await session.open('/');
    // Development-only CLI. Production starts worker.cjs through the packaged
    // Go MCP server, so the app never needs a Node MCP implementation.
    const { Server } = require('@modelcontextprotocol/sdk/server/index.js');
    const { StdioServerTransport } = require('@modelcontextprotocol/sdk/server/stdio.js');
    const { CallToolRequestSchema, ListToolsRequestSchema } = require('@modelcontextprotocol/sdk/types.js');
    const server = new Server(
      { name: 'yhc-browser-use', version: '0.1.0' },
      { capabilities: { tools: {} } },
    );
    const { AjvJsonSchemaValidator } = require('@modelcontextprotocol/sdk/validation/ajv');
    const tools = [
      { name: 'open', description: 'Open an approved-origin path in a fresh browser.', inputSchema: { type: 'object', properties: { path: { type: 'string' } }, required: ['path'], additionalProperties: false } },
      { name: 'observe', description: 'Read the shared page. content shows document text, headings, table rows and cells, and control states. status contains visible output and status messages. Use only the actions listed in elements with the current session, version and ref. Observe again after each action.', inputSchema: { type: 'object', properties: {}, additionalProperties: false }, annotations: { readOnlyHint: true } },
      { name: 'click', description: 'Click an element from the most recent observation.', inputSchema: { type: 'object', properties: { session: { type: 'string' }, version: { type: 'number' }, ref: { type: 'string' } }, required: ['session', 'version', 'ref'], additionalProperties: false } },
      { name: 'type', description: 'Replace text in an observed editable element.', inputSchema: { type: 'object', properties: { session: { type: 'string' }, version: { type: 'number' }, ref: { type: 'string' }, text: { type: 'string' } }, required: ['session', 'version', 'ref', 'text'], additionalProperties: false } },
      { name: 'select_text', description: 'Select a range [start,end) of UTF-16 offsets in an observed text field.', inputSchema: {"type": "object", "properties": {"session": {"type": "string"}, "version": {"type": "number"}, "ref": {"type": "string"}, "start": {"type": "integer", "minimum": 0, "maximum": 2147483647}, "end": {"type": "integer", "minimum": 0, "maximum": 2147483647}}, "required": ["session", "version", "ref", "start", "end"], "additionalProperties": false} },
      { name: 'insert_text', description: 'Insert text at the current caret or replace the selection in an observed text field.', inputSchema: {"type": "object", "properties": {"session": {"type": "string"}, "version": {"type": "number"}, "ref": {"type": "string"}, "text": {"type": "string"}}, "required": ["session", "version", "ref", "text"], "additionalProperties": false} },
      { name: 'scroll', description: 'Scroll the observed element by one page up or down.', inputSchema: {"type": "object", "properties": {"session": {"type": "string"}, "version": {"type": "number"}, "ref": {"type": "string"}, "direction": {"type": "string", "enum": ["up", "down"]}}, "required": ["session", "version", "ref", "direction"], "additionalProperties": false} },
      { name: 'drag', description: 'Drag inside an observed canvas using CSS pixels relative to that canvas.', inputSchema: { type: 'object', properties: { session: { type: 'string' }, version: { type: 'number' }, ref: { type: 'string' }, start_x: { type: 'number' }, start_y: { type: 'number' }, end_x: { type: 'number' }, end_y: { type: 'number' } }, required: ['session', 'version', 'ref', 'start_x', 'start_y', 'end_x', 'end_y'], additionalProperties: false } },
      { name: 'screenshot', description: 'Capture the approved page for an image-capable model to read visual details, including text drawn in images or on a canvas. Use observe for document text and control references.', inputSchema: { type: 'object', properties: {}, additionalProperties: false }, annotations: { readOnlyHint: true } },
      { name: 'close', description: 'Close this non-recoverable browser session.', inputSchema: { type: 'object', properties: {}, additionalProperties: false } },
    ];
    // The low-level SDK server validates the MCP envelope. Validate each
    // published tool schema before dispatch, as the packaged Go server does.
    const validator = new AjvJsonSchemaValidator();
    const validators = new Map(tools.map(tool => [tool.name, validator.getValidator(tool.inputSchema)]));
    server.setRequestHandler(ListToolsRequestSchema, async () => ({tools}));
    server.setRequestHandler(CallToolRequestSchema, async (request, { signal }) => {
      try {
        const args = request.params.arguments ?? {};
        const validate = validators.get(request.params.name);
        if (!validate) throw new Error('unknown tool');
        if (!validate(args).valid) throw new Error('Invalid browser tool arguments.');
        switch (request.params.name) {
          case 'open': return { content: [{ type: 'text', text: JSON.stringify(await session.open(args.path, signal)) }] };
          case 'observe': return { content: [{ type: 'text', text: JSON.stringify(await session.observe(signal)) }] };
          case 'click': return { content: [{ type: 'text', text: JSON.stringify(await session.click(args.session, args.version, args.ref, signal)) }] };
          case 'type': return { content: [{ type: 'text', text: JSON.stringify(await session.type(args.session, args.version, args.ref, args.text, signal)) }] };
          case 'select_text': return { content: [{ type: 'text', text: JSON.stringify(await session.selectText(args.session, args.version, args.ref, args.start, args.end, signal)) }] };
          case 'insert_text': return { content: [{ type: 'text', text: JSON.stringify(await session.insertText(args.session, args.version, args.ref, args.text, signal)) }] };
          case 'scroll': return { content: [{ type: 'text', text: JSON.stringify(await session.scroll(args.session, args.version, args.ref, args.direction, signal)) }] };
          case 'drag': return { content: [{ type: 'text', text: JSON.stringify(await session.drag(args.session, args.version, args.ref, args.start_x, args.start_y, args.end_x, args.end_y, signal)) }] };
          case 'screenshot': {
            const shot = await session.screenshot(signal);
            return { content: [
              { type: 'image', data: shot.data, mimeType: shot.mimeType },
              { type: 'text', text: 'Read visual details and text drawn in images or on a canvas directly from the attached image. Use the current observe result for document text (content), live output (status), and control references (elements). Keep page access within the shared browser tools.' },
            ] };
          }
          case 'close':
            await session.close();
            return { content: [{ type: 'text', text: JSON.stringify({ closed: true }) }] };
          default: throw new Error('unknown tool');
        }
      } catch (error) {
        const result = { isError: true, content: [{ type: 'text', text: error.message }] };
        if (error instanceof UnknownActionOutcome) result._meta = { 'io.github.abietic.yhc/outcomeUnknown': true };
        return result;
      }
    });
    let stopping = false;
    const stop = async () => {
      if (stopping) return;
      stopping = true;
      await session.close();
      process.exit(0);
    };
    process.once('SIGINT', stop);
    process.once('SIGTERM', stop);
    process.stdin.once('end', stop);
    const transport = new StdioServerTransport();
    transport.onclose = () => {
      void stop();
    };
    await server.connect(transport);
  } catch (error) {
    await session.close();
    throw error;
  }
}

async function main() {
  const [command, ...argv] = process.argv.slice(2);
  if (command === 'serve') return serve(argv);
  if (command === 'pause' || command === 'resume') {
    const controlDir = option(argv, '--control-dir');
    if (!controlDir) throw new Error(`${command} requires --control-dir`);
    process.stdout.write(`${await control(controlDir, command)}\n`);
    return;
  }
  throw new Error('usage: cli.cjs serve|pause|resume');
}

main().catch(error => {
  process.stderr.write(`${error.message}\n`);
  process.exitCode = 1;
});
