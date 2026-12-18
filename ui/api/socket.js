import EventEmitter from "events";

const bus = new EventEmitter();

const ws_scheme = window.location.protocol === "https:" ? "wss" : "ws";
const RECONNECT_DELAY = 5000;

let socket = null;
let reconnectTimer = null;
// rooms the page wants to receive, resent whenever the socket (re)connects.
// The page asks for a room right after login, but the socket was opened before
// login (and refused), so it is usually not connected at that moment.
const wanted = new Set();

const isOpen = () => socket !== null && socket.readyState === WebSocket.OPEN;

const control = (type, value) => ({room_name: "", controls: {type, value}});

const send = message => {
    if (isOpen()) {
        socket.send(JSON.stringify(message));
    }
};

const subscribe = room => {
    wanted.add(room);
    if (isOpen()) {
        send(control("subscribe", room));
    } else if (socket === null || socket.readyState === WebSocket.CLOSED) {
        // not connected: try right away instead of waiting for the retry timer,
        // the session may just have been established by a login
        connectNow();
    }
};

const unsubscribe = room => {
    wanted.delete(room);
    send(control("unsubscribe", room));
};

bus.on('log subscribe', () => subscribe("gamelog"));
bus.on('log unsubscribe', () => unsubscribe("gamelog"));
bus.on('server status subscribe', () => subscribe("server_status"));
bus.on('command send', command => send(control("command", command)));

function connectNow() {
    if (reconnectTimer !== null) {
        clearTimeout(reconnectTimer);
        reconnectTimer = null;
    }
    if (socket !== null && socket.readyState !== WebSocket.CLOSED) {
        return;
    }
    connect();
}

function connect() {
    const current = new WebSocket(ws_scheme + "://" + window.location.host + "/ws");
    socket = current;

    current.onmessage = e => {
        const {room_name, message} = JSON.parse(e.data);
        bus.emit(room_name, message);
    }

    current.onerror = () => {
        current.close();
    }

    current.onclose = () => {
        if (socket === current) {
            socket = null;
        }
        // reconnect after 5 seconds
        if (reconnectTimer === null) {
            reconnectTimer = setTimeout(() => {
                reconnectTimer = null;
                connectNow();
            }, RECONNECT_DELAY);
        }
    }

    current.onopen = () => {
        wanted.forEach(room => current.send(JSON.stringify(control("subscribe", room))));
    }
}

connect();

export default bus;
