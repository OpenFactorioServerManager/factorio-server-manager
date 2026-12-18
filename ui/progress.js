import EventEmitter from "events";

// Tracks long running operations (mod install, update all, load from save, ...)
// so a progress indicator can stay visible until they are done, whichever page is open.
const bus = new EventEmitter();
let operations = [];
let nextId = 1;

export const getOperations = () => operations;

const emit = () => bus.emit("change", operations);

export const subscribeProgress = listener => {
    bus.on("change", listener);
    return () => bus.off("change", listener);
};

// trackProgress shows `label` until the promise settles and returns the same promise
export const trackProgress = (label, promise) => {
    const id = nextId++;
    operations = [...operations, {id, label}];
    emit();
    const done = () => {
        operations = operations.filter(op => op.id !== id);
        emit();
    };
    Promise.resolve(promise).then(done, done);
    return promise;
};
