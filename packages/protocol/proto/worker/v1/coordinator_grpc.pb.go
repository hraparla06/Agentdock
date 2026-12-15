// versions:
// - protoc-gen-go-grpc v1.5.1
// - protoc             v3.20.3
// source: worker/v1/coordinator.proto

package workerv1

import (
	context "context"
	grpc "google.golang.org/grpc"
	codes "google.golang.org/grpc/codes"
	status "google.golang.org/grpc/status"
)

// This is a compile-time assertion to ensure that this generated file
// is compatible with the grpc package it is being compiled against.
// Requires gRPC-Go v1.64.0 or later.
const _ = grpc.SupportPackageIsVersion9

const (
	WorkerCoordinator_RegisterWorker_FullMethodName = "/agentdock.worker.v1.WorkerCoordinator/RegisterWorker"
	WorkerCoordinator_ClaimTask_FullMethodName      = "/agentdock.worker.v1.WorkerCoordinator/ClaimTask"
	WorkerCoordinator_RenewLease_FullMethodName     = "/agentdock.worker.v1.WorkerCoordinator/RenewLease"
	WorkerCoordinator_StartTask_FullMethodName      = "/agentdock.worker.v1.WorkerCoordinator/StartTask"
	WorkerCoordinator_CompleteTask_FullMethodName   = "/agentdock.worker.v1.WorkerCoordinator/CompleteTask"
	WorkerCoordinator_ReadCheckpoint_FullMethodName = "/agentdock.worker.v1.WorkerCoordinator/ReadCheckpoint"
	WorkerCoordinator_SaveCheckpoint_FullMethodName = "/agentdock.worker.v1.WorkerCoordinator/SaveCheckpoint"
	WorkerCoordinator_ReapExpired_FullMethodName    = "/agentdock.worker.v1.WorkerCoordinator/ReapExpired"
)

// WorkerCoordinatorClient is the client API for WorkerCoordinator service.
//
// For semantics around ctx use and closing/ending streaming RPCs, please refer to https://pkg.go.dev/google.golang.org/grpc/?tab=doc#ClientConn.NewStream.
type WorkerCoordinatorClient interface {
	RegisterWorker(ctx context.Context, in *RegisterWorkerRequest, opts ...grpc.CallOption) (*RegisterWorkerResponse, error)
	ClaimTask(ctx context.Context, in *ClaimTaskRequest, opts ...grpc.CallOption) (*ClaimTaskResponse, error)
	RenewLease(ctx context.Context, in *RenewLeaseRequest, opts ...grpc.CallOption) (*RenewLeaseResponse, error)
	StartTask(ctx context.Context, in *StartTaskRequest, opts ...grpc.CallOption) (*StartTaskResponse, error)
	CompleteTask(ctx context.Context, in *CompleteTaskRequest, opts ...grpc.CallOption) (*CompleteTaskResponse, error)
	ReadCheckpoint(ctx context.Context, in *ReadCheckpointRequest, opts ...grpc.CallOption) (*CheckpointResponse, error)
	SaveCheckpoint(ctx context.Context, in *SaveCheckpointRequest, opts ...grpc.CallOption) (*CheckpointResponse, error)
	ReapExpired(ctx context.Context, in *ReapExpiredRequest, opts ...grpc.CallOption) (*ReapExpiredResponse, error)
}

type workerCoordinatorClient struct {
	cc grpc.ClientConnInterface
}

func NewWorkerCoordinatorClient(cc grpc.ClientConnInterface) WorkerCoordinatorClient {
	return &workerCoordinatorClient{cc}
}

func (c *workerCoordinatorClient) RegisterWorker(ctx context.Context, in *RegisterWorkerRequest, opts ...grpc.CallOption) (*RegisterWorkerResponse, error) {
	cOpts := append([]grpc.CallOption{grpc.StaticMethod()}, opts...)
	out := new(RegisterWorkerResponse)
	err := c.cc.Invoke(ctx, WorkerCoordinator_RegisterWorker_FullMethodName, in, out, cOpts...)
	if err != nil {
		return nil, err
	}
	return out, nil
}

func (c *workerCoordinatorClient) ClaimTask(ctx context.Context, in *ClaimTaskRequest, opts ...grpc.CallOption) (*ClaimTaskResponse, error) {
	cOpts := append([]grpc.CallOption{grpc.StaticMethod()}, opts...)
	out := new(ClaimTaskResponse)
	err := c.cc.Invoke(ctx, WorkerCoordinator_ClaimTask_FullMethodName, in, out, cOpts...)
	if err != nil {
		return nil, err
	}
	return out, nil
}

func (c *workerCoordinatorClient) RenewLease(ctx context.Context, in *RenewLeaseRequest, opts ...grpc.CallOption) (*RenewLeaseResponse, error) {
	cOpts := append([]grpc.CallOption{grpc.StaticMethod()}, opts...)
	out := new(RenewLeaseResponse)
	err := c.cc.Invoke(ctx, WorkerCoordinator_RenewLease_FullMethodName, in, out, cOpts...)
	if err != nil {
		return nil, err
	}
	return out, nil
}

func (c *workerCoordinatorClient) StartTask(ctx context.Context, in *StartTaskRequest, opts ...grpc.CallOption) (*StartTaskResponse, error) {
	cOpts := append([]grpc.CallOption{grpc.StaticMethod()}, opts...)
	out := new(StartTaskResponse)
	err := c.cc.Invoke(ctx, WorkerCoordinator_StartTask_FullMethodName, in, out, cOpts...)
	if err != nil {
		return nil, err
	}
	return out, nil
}

func (c *workerCoordinatorClient) CompleteTask(ctx context.Context, in *CompleteTaskRequest, opts ...grpc.CallOption) (*CompleteTaskResponse, error) {
	cOpts := append([]grpc.CallOption{grpc.StaticMethod()}, opts...)
	out := new(CompleteTaskResponse)
	err := c.cc.Invoke(ctx, WorkerCoordinator_CompleteTask_FullMethodName, in, out, cOpts...)
	if err != nil {
		return nil, err
	}
	return out, nil
}

func (c *workerCoordinatorClient) ReadCheckpoint(ctx context.Context, in *ReadCheckpointRequest, opts ...grpc.CallOption) (*CheckpointResponse, error) {
	cOpts := append([]grpc.CallOption{grpc.StaticMethod()}, opts...)
	out := new(CheckpointResponse)
	err := c.cc.Invoke(ctx, WorkerCoordinator_ReadCheckpoint_FullMethodName, in, out, cOpts...)
	if err != nil {
		return nil, err
	}
	return out, nil
}

func (c *workerCoordinatorClient) SaveCheckpoint(ctx context.Context, in *SaveCheckpointRequest, opts ...grpc.CallOption) (*CheckpointResponse, error) {
	cOpts := append([]grpc.CallOption{grpc.StaticMethod()}, opts...)
	out := new(CheckpointResponse)
	err := c.cc.Invoke(ctx, WorkerCoordinator_SaveCheckpoint_FullMethodName, in, out, cOpts...)
	if err != nil {
		return nil, err
	}
	return out, nil
}

func (c *workerCoordinatorClient) ReapExpired(ctx context.Context, in *ReapExpiredRequest, opts ...grpc.CallOption) (*ReapExpiredResponse, error) {
	cOpts := append([]grpc.CallOption{grpc.StaticMethod()}, opts...)
	out := new(ReapExpiredResponse)
	err := c.cc.Invoke(ctx, WorkerCoordinator_ReapExpired_FullMethodName, in, out, cOpts...)
	if err != nil {
		return nil, err
	}
	return out, nil
}

// WorkerCoordinatorServer is the server API for WorkerCoordinator service.
// All implementations must embed UnimplementedWorkerCoordinatorServer
// for forward compatibility.
type WorkerCoordinatorServer interface {
	RegisterWorker(context.Context, *RegisterWorkerRequest) (*RegisterWorkerResponse, error)
	ClaimTask(context.Context, *ClaimTaskRequest) (*ClaimTaskResponse, error)
	RenewLease(context.Context, *RenewLeaseRequest) (*RenewLeaseResponse, error)
	StartTask(context.Context, *StartTaskRequest) (*StartTaskResponse, error)
	CompleteTask(context.Context, *CompleteTaskRequest) (*CompleteTaskResponse, error)
	ReadCheckpoint(context.Context, *ReadCheckpointRequest) (*CheckpointResponse, error)
	SaveCheckpoint(context.Context, *SaveCheckpointRequest) (*CheckpointResponse, error)
	ReapExpired(context.Context, *ReapExpiredRequest) (*ReapExpiredResponse, error)
	mustEmbedUnimplementedWorkerCoordinatorServer()
}

// UnimplementedWorkerCoordinatorServer must be embedded to have
// forward compatible implementations.
//
// NOTE: this should be embedded by value instead of pointer to avoid a nil
// pointer dereference when methods are called.
type UnimplementedWorkerCoordinatorServer struct{}

func (UnimplementedWorkerCoordinatorServer) RegisterWorker(context.Context, *RegisterWorkerRequest) (*RegisterWorkerResponse, error) {
	return nil, status.Errorf(codes.Unimplemented, "method RegisterWorker not implemented")
}
func (UnimplementedWorkerCoordinatorServer) ClaimTask(context.Context, *ClaimTaskRequest) (*ClaimTaskResponse, error) {
	return nil, status.Errorf(codes.Unimplemented, "method ClaimTask not implemented")
}
func (UnimplementedWorkerCoordinatorServer) RenewLease(context.Context, *RenewLeaseRequest) (*RenewLeaseResponse, error) {
	return nil, status.Errorf(codes.Unimplemented, "method RenewLease not implemented")
}
func (UnimplementedWorkerCoordinatorServer) StartTask(context.Context, *StartTaskRequest) (*StartTaskResponse, error) {
	return nil, status.Errorf(codes.Unimplemented, "method StartTask not implemented")
}
func (UnimplementedWorkerCoordinatorServer) CompleteTask(context.Context, *CompleteTaskRequest) (*CompleteTaskResponse, error) {
	return nil, status.Errorf(codes.Unimplemented, "method CompleteTask not implemented")
}
func (UnimplementedWorkerCoordinatorServer) ReadCheckpoint(context.Context, *ReadCheckpointRequest) (*CheckpointResponse, error) {
	return nil, status.Errorf(codes.Unimplemented, "method ReadCheckpoint not implemented")
}
func (UnimplementedWorkerCoordinatorServer) SaveCheckpoint(context.Context, *SaveCheckpointRequest) (*CheckpointResponse, error) {
	return nil, status.Errorf(codes.Unimplemented, "method SaveCheckpoint not implemented")
}
func (UnimplementedWorkerCoordinatorServer) ReapExpired(context.Context, *ReapExpiredRequest) (*ReapExpiredResponse, error) {
	return nil, status.Errorf(codes.Unimplemented, "method ReapExpired not implemented")
}
func (UnimplementedWorkerCoordinatorServer) mustEmbedUnimplementedWorkerCoordinatorServer() {}
func (UnimplementedWorkerCoordinatorServer) testEmbeddedByValue()                           {}

// UnsafeWorkerCoordinatorServer may be embedded to opt out of forward compatibility for this service.
// Use of this interface is not recommended, as added methods to WorkerCoordinatorServer will
// result in compilation errors.
type UnsafeWorkerCoordinatorServer interface {
	mustEmbedUnimplementedWorkerCoordinatorServer()
}

func RegisterWorkerCoordinatorServer(s grpc.ServiceRegistrar, srv WorkerCoordinatorServer) {
	// If the following call pancis, it indicates UnimplementedWorkerCoordinatorServer was
	// embedded by pointer and is nil.  This will cause panics if an
	// unimplemented method is ever invoked, so we test this at initialization
	// time to prevent it from happening at runtime later due to I/O.
	if t, ok := srv.(interface{ testEmbeddedByValue() }); ok {
		t.testEmbeddedByValue()
	}
	s.RegisterService(&WorkerCoordinator_ServiceDesc, srv)
}

func _WorkerCoordinator_RegisterWorker_Handler(srv interface{}, ctx context.Context, dec func(interface{}) error, interceptor grpc.UnaryServerInterceptor) (interface{}, error) {
	in := new(RegisterWorkerRequest)
	if err := dec(in); err != nil {
		return nil, err
	}
	if interceptor == nil {
		return srv.(WorkerCoordinatorServer).RegisterWorker(ctx, in)
	}
	info := &grpc.UnaryServerInfo{
		Server:     srv,
		FullMethod: WorkerCoordinator_RegisterWorker_FullMethodName,
	}
	handler := func(ctx context.Context, req interface{}) (interface{}, error) {
		return srv.(WorkerCoordinatorServer).RegisterWorker(ctx, req.(*RegisterWorkerRequest))
	}
	return interceptor(ctx, in, info, handler)
}

func _WorkerCoordinator_ClaimTask_Handler(srv interface{}, ctx context.Context, dec func(interface{}) error, interceptor grpc.UnaryServerInterceptor) (interface{}, error) {
	in := new(ClaimTaskRequest)
	if err := dec(in); err != nil {
		return nil, err
	}
	if interceptor == nil {
		return srv.(WorkerCoordinatorServer).ClaimTask(ctx, in)
	}
	info := &grpc.UnaryServerInfo{
		Server:     srv,
		FullMethod: WorkerCoordinator_ClaimTask_FullMethodName,
	}
	handler := func(ctx context.Context, req interface{}) (interface{}, error) {
		return srv.(WorkerCoordinatorServer).ClaimTask(ctx, req.(*ClaimTaskRequest))
	}
	return interceptor(ctx, in, info, handler)
}

func _WorkerCoordinator_RenewLease_Handler(srv interface{}, ctx context.Context, dec func(interface{}) error, interceptor grpc.UnaryServerInterceptor) (interface{}, error) {
	in := new(RenewLeaseRequest)
	if err := dec(in); err != nil {
		return nil, err
	}
	if interceptor == nil {
		return srv.(WorkerCoordinatorServer).RenewLease(ctx, in)
	}
	info := &grpc.UnaryServerInfo{
		Server:     srv,
		FullMethod: WorkerCoordinator_RenewLease_FullMethodName,
	}
	handler := func(ctx context.Context, req interface{}) (interface{}, error) {
		return srv.(WorkerCoordinatorServer).RenewLease(ctx, req.(*RenewLeaseRequest))
	}
	return interceptor(ctx, in, info, handler)
}

func _WorkerCoordinator_StartTask_Handler(srv interface{}, ctx context.Context, dec func(interface{}) error, interceptor grpc.UnaryServerInterceptor) (interface{}, error) {
	in := new(StartTaskRequest)
	if err := dec(in); err != nil {
		return nil, err
	}
	if interceptor == nil {
		return srv.(WorkerCoordinatorServer).StartTask(ctx, in)
	}
	info := &grpc.UnaryServerInfo{
		Server:     srv,
		FullMethod: WorkerCoordinator_StartTask_FullMethodName,
	}
	handler := func(ctx context.Context, req interface{}) (interface{}, error) {
		return srv.(WorkerCoordinatorServer).StartTask(ctx, req.(*StartTaskRequest))
	}
	return interceptor(ctx, in, info, handler)
}

func _WorkerCoordinator_CompleteTask_Handler(srv interface{}, ctx context.Context, dec func(interface{}) error, interceptor grpc.UnaryServerInterceptor) (interface{}, error) {
	in := new(CompleteTaskRequest)
	if err := dec(in); err != nil {
		return nil, err
	}
	if interceptor == nil {
		return srv.(WorkerCoordinatorServer).CompleteTask(ctx, in)
	}
	info := &grpc.UnaryServerInfo{
		Server:     srv,
		FullMethod: WorkerCoordinator_CompleteTask_FullMethodName,
	}
	handler := func(ctx context.Context, req interface{}) (interface{}, error) {
		return srv.(WorkerCoordinatorServer).CompleteTask(ctx, req.(*CompleteTaskRequest))
	}
	return interceptor(ctx, in, info, handler)
}

func _WorkerCoordinator_ReadCheckpoint_Handler(srv interface{}, ctx context.Context, dec func(interface{}) error, interceptor grpc.UnaryServerInterceptor) (interface{}, error) {
	in := new(ReadCheckpointRequest)
	if err := dec(in); err != nil {
		return nil, err
	}
	if interceptor == nil {
		return srv.(WorkerCoordinatorServer).ReadCheckpoint(ctx, in)
	}
	info := &grpc.UnaryServerInfo{
		Server:     srv,
		FullMethod: WorkerCoordinator_ReadCheckpoint_FullMethodName,
	}
	handler := func(ctx context.Context, req interface{}) (interface{}, error) {
		return srv.(WorkerCoordinatorServer).ReadCheckpoint(ctx, req.(*ReadCheckpointRequest))
	}
	return interceptor(ctx, in, info, handler)
}

func _WorkerCoordinator_SaveCheckpoint_Handler(srv interface{}, ctx context.Context, dec func(interface{}) error, interceptor grpc.UnaryServerInterceptor) (interface{}, error) {
	in := new(SaveCheckpointRequest)
	if err := dec(in); err != nil {
		return nil, err
	}
	if interceptor == nil {
		return srv.(WorkerCoordinatorServer).SaveCheckpoint(ctx, in)
	}
	info := &grpc.UnaryServerInfo{
		Server:     srv,
		FullMethod: WorkerCoordinator_SaveCheckpoint_FullMethodName,
	}
	handler := func(ctx context.Context, req interface{}) (interface{}, error) {
		return srv.(WorkerCoordinatorServer).SaveCheckpoint(ctx, req.(*SaveCheckpointRequest))
	}
	return interceptor(ctx, in, info, handler)
}

func _WorkerCoordinator_ReapExpired_Handler(srv interface{}, ctx context.Context, dec func(interface{}) error, interceptor grpc.UnaryServerInterceptor) (interface{}, error) {
	in := new(ReapExpiredRequest)
	if err := dec(in); err != nil {
		return nil, err
	}
	if interceptor == nil {
		return srv.(WorkerCoordinatorServer).ReapExpired(ctx, in)
	}
	info := &grpc.UnaryServerInfo{
		Server:     srv,
		FullMethod: WorkerCoordinator_ReapExpired_FullMethodName,
	}
	handler := func(ctx context.Context, req interface{}) (interface{}, error) {
		return srv.(WorkerCoordinatorServer).ReapExpired(ctx, req.(*ReapExpiredRequest))
	}
	return interceptor(ctx, in, info, handler)
}

// WorkerCoordinator_ServiceDesc is the grpc.ServiceDesc for WorkerCoordinator service.
// It's only intended for direct use with grpc.RegisterService,
// and not to be introspected or modified (even as a copy)
var WorkerCoordinator_ServiceDesc = grpc.ServiceDesc{
	ServiceName: "agentdock.worker.v1.WorkerCoordinator",
	HandlerType: (*WorkerCoordinatorServer)(nil),
	Methods: []grpc.MethodDesc{
		{
			MethodName: "RegisterWorker",
			Handler:    _WorkerCoordinator_RegisterWorker_Handler,
		},
		{
			MethodName: "ClaimTask",
			Handler:    _WorkerCoordinator_ClaimTask_Handler,
		},
		{
			MethodName: "RenewLease",
			Handler:    _WorkerCoordinator_RenewLease_Handler,
		},
		{
			MethodName: "StartTask",
			Handler:    _WorkerCoordinator_StartTask_Handler,
		},
		{
			MethodName: "CompleteTask",
			Handler:    _WorkerCoordinator_CompleteTask_Handler,
		},
		{
			MethodName: "ReadCheckpoint",
			Handler:    _WorkerCoordinator_ReadCheckpoint_Handler,
		},
		{
			MethodName: "SaveCheckpoint",
			Handler:    _WorkerCoordinator_SaveCheckpoint_Handler,
		},
		{
			MethodName: "ReapExpired",
			Handler:    _WorkerCoordinator_ReapExpired_Handler,
		},
	},
	Streams:  []grpc.StreamDesc{},
	Metadata: "worker/v1/coordinator.proto",
}
