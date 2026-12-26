// The "herdr" module, answered by the FakeHerdr of the running test.

let current;

export function connect(fake) {
  current = fake;
}

export const agents = () => current.agents;
export const appHome = () => "/herdr";
export const checking = () => current.checking;
export const closeOverlay = (id) => { current.closed.push(id); };
export const exec = (...args) => current.exec(...args);
export const focused = () => current.focused;
export const hc = (args) => current.hc(args);
export const nextCommand = () => current.nextCommand();
export const notify = (notification) => { current.notifications.push(notification); };
export const openOverlay = (overlay) => { current.overlays.push(overlay); };
export const props = () => current.props;
export const readTextFile = async (path) => current.files[path] ?? null;
export const run = (command) => { current.send(command); };
export const setShared = (key, value) => { current.shared[key] = structuredClone(value); return null; };
export const shared = (key) => current.shared[key];
export const spaces = () => current.spaces;
export const theme = () => new Proxy({}, { get: (_, name) => name });
export const window = () => ({ visible: current.visible });
export const writeTextFile = async (path, text, expected) => {
  if ((current.files[path] ?? null) !== expected) throw new Error(`${path} changed`);
  current.files[path] = text;
};
