FROM python:3.12-slim
WORKDIR /test
RUN pip install --no-cache-dir grpcio==1.75.1 grpcio-tools==1.75.1 protobuf==6.32.1
COPY packages/protocol/proto/ /test/proto/
COPY services/agent-runtime/src/ /test/src/
COPY tests/integration/worker-recovery.py tests/integration/tool-recovery.py /test/
RUN python -m grpc_tools.protoc -I /test/proto --python_out=/test /test/proto/worker/v1/coordinator.proto
ENV PYTHONPATH=/test:/test/src
ENTRYPOINT ["python", "/test/worker-recovery.py"]
