use std::sync::{Arc, Mutex};
use std::thread;
use std::time::Duration;

use serde_json::Value;

pub type Transport = Arc<dyn Fn(&str, &[u8]) + Send + Sync>;

pub struct BatchExporter {
    endpoint: String,
    envelope: Arc<dyn Fn(Vec<Value>) -> Value + Send + Sync>,
    batch_size: usize,
    max_queue: usize,
    transport: Transport,
    buf: Mutex<Vec<Value>>,
    closed: Mutex<bool>,
    timer_stop: Mutex<Option<std::sync::mpsc::Sender<()>>>,
}

impl BatchExporter {
    pub fn new(
        endpoint: String,
        envelope: Arc<dyn Fn(Vec<Value>) -> Value + Send + Sync>,
        transport: Option<Transport>,
    ) -> Arc<Self> {
        let exporter = Arc::new(Self {
            endpoint,
            envelope,
            batch_size: 50,
            max_queue: 1000,
            transport: transport.unwrap_or_else(|| Arc::new(disabled_transport)),
            buf: Mutex::new(Vec::new()),
            closed: Mutex::new(false),
            timer_stop: Mutex::new(None),
        });
        exporter.arm_timer();
        exporter
    }

    fn arm_timer(self: &Arc<Self>) {
        if self.closed.lock().map(|closed| *closed).unwrap_or(true) {
            return;
        }
        let (tx, rx) = std::sync::mpsc::channel();
        if let Ok(mut stop) = self.timer_stop.lock() {
            *stop = Some(tx);
        } else {
            return;
        }
        let exporter = Arc::clone(self);
        thread::Builder::new()
            .name("decepticon-telemetry".into())
            .spawn(move || {
                if rx.recv_timeout(Duration::from_secs(30)).is_err() {
                    exporter.flush();
                    if !exporter.closed.lock().map(|closed| *closed).unwrap_or(true) {
                        exporter.arm_timer();
                    }
                }
            })
            .ok();
    }

    pub fn record(&self, event: Value) {
        let Ok(mut buf) = self.buf.lock() else {
            return;
        };
        if self.closed.lock().map(|closed| *closed).unwrap_or(true) {
            return;
        }
        if buf.len() >= self.max_queue {
            buf.remove(0);
        }
        buf.push(event);
        let full = buf.len() >= self.batch_size;
        drop(buf);
        if full {
            self.flush();
        }
    }

    pub fn flush(&self) {
        let batch = {
            let Ok(mut buf) = self.buf.lock() else {
                return;
            };
            if buf.is_empty() {
                return;
            }
            std::mem::take(&mut *buf)
        };
        let body = match serde_json::to_vec(&(self.envelope)(batch)) {
            Ok(bytes) => bytes,
            Err(_) => return,
        };
        (self.transport)(&self.endpoint, &body);
    }

    pub fn close(&self) {
        if let Ok(mut closed) = self.closed.lock() {
            *closed = true;
        }
        if let Ok(mut stop) = self.timer_stop.lock()
            && let Some(stop) = stop.take()
        {
            let _ = stop.send(());
        }
        self.flush();
    }
}

// External usage telemetry is not available in this edition.
fn disabled_transport(_url: &str, _body: &[u8]) {}
